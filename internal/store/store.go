// Package store 封装 SQLite（纯 Go 的 modernc.org/sqlite）持久化。
package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Sakuralaaa/proxy-pool-panel/internal/proxy"
	_ "modernc.org/sqlite"
)

// Store 持有读写两个连接池：写连接单线程，读连接可并发（WAL 模式下互不阻塞）。
type Store struct {
	w *sql.DB
	r *sql.DB
}

const schema = `
CREATE TABLE IF NOT EXISTS settings(key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS sources(
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  name TEXT NOT NULL,
  url TEXT NOT NULL UNIQUE,
  protocol TEXT NOT NULL DEFAULT 'socks5',
  enabled INTEGER NOT NULL DEFAULT 1,
  upstream_checked INTEGER NOT NULL DEFAULT 0,
  builtin INTEGER NOT NULL DEFAULT 0,
  note TEXT NOT NULL DEFAULT '',
  last_fetch_at INTEGER NOT NULL DEFAULT 0,
  last_count INTEGER NOT NULL DEFAULT 0,
  last_new INTEGER NOT NULL DEFAULT 0,
  last_error TEXT NOT NULL DEFAULT '',
  last_duration_ms INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS proxies(
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  key TEXT NOT NULL UNIQUE,
  protocol TEXT NOT NULL,
  host TEXT NOT NULL,
  port INTEGER NOT NULL,
  username TEXT NOT NULL DEFAULT '',
  password TEXT NOT NULL DEFAULT '',
  first_seen INTEGER NOT NULL,
  last_seen INTEGER NOT NULL,
  last_check_at INTEGER NOT NULL DEFAULT 0,
  next_check_at INTEGER NOT NULL DEFAULT 0,
  last_ok_at INTEGER NOT NULL DEFAULT 0,
  alive INTEGER NOT NULL DEFAULT 0,
  latency_ms INTEGER NOT NULL DEFAULT 0,
  exit_ip TEXT NOT NULL DEFAULT '',
  country TEXT NOT NULL DEFAULT '',
  asn INTEGER NOT NULL DEFAULT 0,
  as_org TEXT NOT NULL DEFAULT '',
  checks INTEGER NOT NULL DEFAULT 0,
  successes INTEGER NOT NULL DEFAULT 0,
  history TEXT NOT NULL DEFAULT '',
  success_rate REAL NOT NULL DEFAULT 0,
  consec_fail INTEGER NOT NULL DEFAULT 0,
  last_error TEXT NOT NULL DEFAULT '',
  speed_kbps REAL NOT NULL DEFAULT 0,
  speed_at INTEGER NOT NULL DEFAULT 0,
  archived INTEGER NOT NULL DEFAULT 0,
  archived_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_proxies_due ON proxies(archived, next_check_at);
CREATE INDEX IF NOT EXISTS idx_proxies_alive ON proxies(archived, alive, latency_ms);
CREATE INDEX IF NOT EXISTS idx_proxies_country ON proxies(country);
CREATE TABLE IF NOT EXISTS proxy_sources(
  proxy_id INTEGER NOT NULL,
  source_id INTEGER NOT NULL,
  last_seen INTEGER NOT NULL,
  PRIMARY KEY(proxy_id, source_id)
) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS idx_ps_source ON proxy_sources(source_id);
CREATE TABLE IF NOT EXISTS api_keys(
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  label TEXT NOT NULL,
  key_hash TEXT NOT NULL UNIQUE,
  prefix TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  last_used_at INTEGER NOT NULL DEFAULT 0,
  uses INTEGER NOT NULL DEFAULT 0,
  revoked INTEGER NOT NULL DEFAULT 0
);
`

// Open 打开（或创建）数据库。
func Open(dataDir string) (*Store, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, err
	}
	path := filepath.Join(dataDir, "pool.db")
	dsn := "file:" + path + "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(10000)&_pragma=synchronous(NORMAL)&_pragma=foreign_keys(OFF)&_txlock=immediate"
	w, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	w.SetMaxOpenConns(1)
	if _, err := w.Exec(schema); err != nil {
		w.Close()
		return nil, fmt.Errorf("初始化数据库: %w", err)
	}
	if err := migrate(w); err != nil {
		w.Close()
		return nil, fmt.Errorf("升级数据库: %w", err)
	}
	r, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(10000)&_pragma=query_only(1)")
	if err != nil {
		w.Close()
		return nil, err
	}
	r.SetMaxOpenConns(4)
	return &Store{w: w, r: r}, nil
}

// migrate 为旧库补充后续版本新增的列（幂等）。
func migrate(w *sql.DB) error {
	have := map[string]bool{}
	rows, err := w.Query(`PRAGMA table_info(proxies)`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var cid, notnull, pk int
		var name, typ string
		var def any
		if err := rows.Scan(&cid, &name, &typ, &notnull, &def, &pk); err != nil {
			rows.Close()
			return err
		}
		have[name] = true
	}
	rows.Close()
	cols := []struct{ name, def string }{
		{"ip_type", "TEXT NOT NULL DEFAULT ''"},
		{"ip_type_conf", "INTEGER NOT NULL DEFAULT 0"},
		{"ip_type_src", "TEXT NOT NULL DEFAULT ''"},
		{"reg_country", "TEXT NOT NULL DEFAULT ''"},
		{"native", "INTEGER NOT NULL DEFAULT -1"},
	}
	for _, c := range cols {
		if have[c.name] {
			continue
		}
		if _, err := w.Exec(`ALTER TABLE proxies ADD COLUMN ` + c.name + ` ` + c.def); err != nil {
			return err
		}
	}
	_, err = w.Exec(`CREATE INDEX IF NOT EXISTS idx_proxies_iptype ON proxies(ip_type, native)`)
	return err
}

// Close 关闭数据库。
func (s *Store) Close() error {
	s.r.Close()
	return s.w.Close()
}

// Ping 用于健康检查。
func (s *Store) Ping(ctx context.Context) error { return s.r.PingContext(ctx) }

// ---------- settings ----------

// GetSetting 读取设置。
func (s *Store) GetSetting(key string) (string, error) {
	var v string
	err := s.r.QueryRow(`SELECT value FROM settings WHERE key=?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

// SetSetting 写入设置。
func (s *Store) SetSetting(key, value string) error {
	_, err := s.w.Exec(`INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value)
	return err
}

// ---------- sources ----------

// Source 是一个订阅源。
type Source struct {
	ID              int64  `json:"id"`
	Name            string `json:"name"`
	URL             string `json:"url"`
	Protocol        string `json:"protocol"`
	Enabled         bool   `json:"enabled"`
	UpstreamChecked bool   `json:"upstream_checked"`
	Builtin         bool   `json:"builtin"`
	Note            string `json:"note"`
	LastFetchAt     int64  `json:"last_fetch_at"`
	LastCount       int    `json:"last_count"`
	LastNew         int    `json:"last_new"`
	LastError       string `json:"last_error"`
	LastDurationMs  int64  `json:"last_duration_ms"`
	CreatedAt       int64  `json:"created_at"`
	Listed          int    `json:"listed"`
	Alive           int    `json:"alive"`
}

// SeedSources 首次启动时写入内置源（已存在的 URL 不覆盖，用户删除过的不会恢复）。
func (s *Store) SeedSources() error {
	seeded, _ := s.GetSetting("sources_seeded")
	if seeded == "1" {
		return nil
	}
	now := time.Now().Unix()
	for _, d := range DefaultSources {
		_, err := s.w.Exec(`INSERT INTO sources(name,url,protocol,enabled,upstream_checked,builtin,note,created_at) VALUES(?,?,?,?,?,1,?,?) ON CONFLICT(url) DO NOTHING`,
			d.Name, d.URL, d.Protocol, b2i(d.Enabled), b2i(d.UpstreamChecked), d.Note, now)
		if err != nil {
			return err
		}
	}
	return s.SetSetting("sources_seeded", "1")
}

// RestoreDefaultSources 把缺失的内置源补回来。
func (s *Store) RestoreDefaultSources() (int, error) {
	now := time.Now().Unix()
	n := 0
	for _, d := range DefaultSources {
		res, err := s.w.Exec(`INSERT INTO sources(name,url,protocol,enabled,upstream_checked,builtin,note,created_at) VALUES(?,?,?,?,?,1,?,?) ON CONFLICT(url) DO NOTHING`,
			d.Name, d.URL, d.Protocol, b2i(d.Enabled), b2i(d.UpstreamChecked), d.Note, now)
		if err != nil {
			return n, err
		}
		if a, _ := res.RowsAffected(); a > 0 {
			n++
		}
	}
	return n, nil
}

const sourceCols = `id,name,url,protocol,enabled,upstream_checked,builtin,note,last_fetch_at,last_count,last_new,last_error,last_duration_ms,created_at`

func scanSource(sc interface{ Scan(...any) error }, extra ...any) (Source, error) {
	var x Source
	var en, uc, bi int
	dst := []any{&x.ID, &x.Name, &x.URL, &x.Protocol, &en, &uc, &bi, &x.Note, &x.LastFetchAt, &x.LastCount, &x.LastNew, &x.LastError, &x.LastDurationMs, &x.CreatedAt}
	dst = append(dst, extra...)
	err := sc.Scan(dst...)
	x.Enabled, x.UpstreamChecked, x.Builtin = en == 1, uc == 1, bi == 1
	return x, err
}

// ListSources 返回全部源及其收录/存活数量。
func (s *Store) ListSources() ([]Source, error) {
	rows, err := s.r.Query(`SELECT ` + sourceCols + `,
	  (SELECT COUNT(*) FROM proxy_sources ps JOIN proxies p ON p.id=ps.proxy_id WHERE ps.source_id=sources.id AND p.archived=0),
	  (SELECT COUNT(*) FROM proxy_sources ps JOIN proxies p ON p.id=ps.proxy_id WHERE ps.source_id=sources.id AND p.archived=0 AND p.alive=1)
	  FROM sources ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Source
	for rows.Next() {
		var listed, alive int
		x, err := scanSource(rows, &listed, &alive)
		if err != nil {
			return nil, err
		}
		x.Listed, x.Alive = listed, alive
		out = append(out, x)
	}
	return out, rows.Err()
}

// GetSource 读取单个源。
func (s *Store) GetSource(id int64) (Source, error) {
	return scanSource(s.r.QueryRow(`SELECT `+sourceCols+` FROM sources WHERE id=?`, id))
}

// CreateSource 新增源。
func (s *Store) CreateSource(x Source) (int64, error) {
	res, err := s.w.Exec(`INSERT INTO sources(name,url,protocol,enabled,upstream_checked,builtin,note,created_at) VALUES(?,?,?,?,?,0,?,?)`,
		x.Name, x.URL, x.Protocol, b2i(x.Enabled), b2i(x.UpstreamChecked), x.Note, time.Now().Unix())
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return 0, errors.New("该地址已存在")
		}
		return 0, err
	}
	return res.LastInsertId()
}

// UpdateSource 修改源。
func (s *Store) UpdateSource(x Source) error {
	_, err := s.w.Exec(`UPDATE sources SET name=?,url=?,protocol=?,enabled=?,upstream_checked=?,note=? WHERE id=?`,
		x.Name, x.URL, x.Protocol, b2i(x.Enabled), b2i(x.UpstreamChecked), x.Note, x.ID)
	if err != nil && strings.Contains(err.Error(), "UNIQUE") {
		return errors.New("该地址已存在")
	}
	return err
}

// DeleteSource 删除源及其关联；不再被任何源收录的代理保留，由清理任务按规则处理。
func (s *Store) DeleteSource(id int64) error {
	tx, err := s.w.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM proxy_sources WHERE source_id=?`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM sources WHERE id=?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// RecordFetch 记录一次抓取结果。
func (s *Store) RecordFetch(id int64, count, newCount int, errMsg string, dur time.Duration) error {
	_, err := s.w.Exec(`UPDATE sources SET last_fetch_at=?,last_count=?,last_new=?,last_error=?,last_duration_ms=? WHERE id=?`,
		time.Now().Unix(), count, newCount, errMsg, dur.Milliseconds(), id)
	return err
}

// UpsertProxies 写入抓取到的代理，记录来源，返回新增数量。
// 已归档的代理如果在归档超过 retryAfter 后再次被列出，会被恢复并重新检测。
func (s *Store) UpsertProxies(sourceID int64, list []proxy.Proxy, retryAfter time.Duration) (int, error) {
	now := time.Now().Unix()
	cut := now - int64(retryAfter.Seconds())
	tx, err := s.w.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	ins, err := tx.Prepare(`INSERT INTO proxies(key,protocol,host,port,username,password,first_seen,last_seen) VALUES(?,?,?,?,?,?,?,?)
	  ON CONFLICT(key) DO UPDATE SET last_seen=excluded.last_seen,
	    next_check_at=CASE WHEN archived=1 AND archived_at<? THEN 0 ELSE next_check_at END,
	    consec_fail=CASE WHEN archived=1 AND archived_at<? THEN 0 ELSE consec_fail END,
	    archived=CASE WHEN archived=1 AND archived_at<? THEN 0 ELSE archived END
	  RETURNING id, first_seen`)
	if err != nil {
		return 0, err
	}
	defer ins.Close()
	exists, err := tx.Prepare(`SELECT 1 FROM proxies WHERE key=?`)
	if err != nil {
		return 0, err
	}
	defer exists.Close()
	link, err := tx.Prepare(`INSERT INTO proxy_sources(proxy_id,source_id,last_seen) VALUES(?,?,?) ON CONFLICT(proxy_id,source_id) DO UPDATE SET last_seen=excluded.last_seen`)
	if err != nil {
		return 0, err
	}
	defer link.Close()
	newCount := 0
	for _, p := range list {
		var id, first int64
		var one int
		if exists.QueryRow(p.Key()).Scan(&one) != nil {
			newCount++
		}
		if err := ins.QueryRow(p.Key(), p.Protocol, p.Host, p.Port, p.User, p.Pass, now, now, cut, cut, cut).Scan(&id, &first); err != nil {
			return 0, err
		}
		if _, err := link.Exec(id, sourceID, now); err != nil {
			return 0, err
		}
	}
	// 本次未出现在该源中的旧关联删除（保持“哪些源列出了它”准确）
	if _, err := tx.Exec(`DELETE FROM proxy_sources WHERE source_id=? AND last_seen<?`, sourceID, now); err != nil {
		return 0, err
	}
	return newCount, tx.Commit()
}

// ---------- check scheduling ----------

// CheckRow 是待检测代理的快照。
type CheckRow struct {
	ID         int64
	Proxy      proxy.Proxy
	Alive      bool
	ConsecFail int
	History    string
	Checks     int
	Successes  int
}

// LeaseDue 选出到期需要检测的代理，并把 next_check_at 推后（租约），防止重复调度。
// 优先级：当前存活 > 从未检测 > 失效。
func (s *Store) LeaseDue(limit int, lease time.Duration) ([]CheckRow, error) {
	now := time.Now().Unix()
	tx, err := s.w.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	rows, err := tx.Query(`SELECT id,protocol,host,port,username,password,alive,consec_fail,history,checks,successes FROM proxies
	  WHERE archived=0 AND next_check_at<=?
	  ORDER BY CASE WHEN alive=1 THEN 0 WHEN last_check_at=0 THEN 1 ELSE 2 END, next_check_at LIMIT ?`, now, limit)
	if err != nil {
		return nil, err
	}
	var out []CheckRow
	for rows.Next() {
		var r CheckRow
		var alive int
		if err := rows.Scan(&r.ID, &r.Proxy.Protocol, &r.Proxy.Host, &r.Proxy.Port, &r.Proxy.User, &r.Proxy.Pass, &alive, &r.ConsecFail, &r.History, &r.Checks, &r.Successes); err != nil {
			rows.Close()
			return nil, err
		}
		r.Alive = alive == 1
		out = append(out, r)
	}
	rows.Close()
	if len(out) == 0 {
		return nil, nil
	}
	st, err := tx.Prepare(`UPDATE proxies SET next_check_at=? WHERE id=?`)
	if err != nil {
		return nil, err
	}
	defer st.Close()
	until := now + int64(lease.Seconds())
	for _, r := range out {
		if _, err := st.Exec(until, r.ID); err != nil {
			return nil, err
		}
	}
	return out, tx.Commit()
}

// CheckUpdate 是一次检测要写回的数据。
type CheckUpdate struct {
	ID          int64
	Now         int64
	NextCheckAt int64
	OK          bool
	LatencyMs   int
	ExitIP      string
	Country     string
	ASN         uint
	ASOrg       string
	IPType      string // 为空表示本次不更新分类
	IPTypeConf  int
	IPTypeSrc   string
	RegCountry  string
	Native      int
	History     string
	SuccessRate float64
	ConsecFail  int
	Err         string
	Archive     bool
	Delete      bool
}

// ApplyChecks 批量写回检测结果。
func (s *Store) ApplyChecks(ups []CheckUpdate) error {
	if len(ups) == 0 {
		return nil
	}
	tx, err := s.w.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	upd, err := tx.Prepare(`UPDATE proxies SET last_check_at=?, next_check_at=?,
	  last_ok_at=CASE WHEN ?=1 THEN ? ELSE last_ok_at END,
	  alive=?,
	  latency_ms=CASE WHEN ?=1 THEN ? ELSE latency_ms END,
	  exit_ip=CASE WHEN ?<>'' THEN ? ELSE exit_ip END,
	  country=CASE WHEN ?<>'' THEN ? ELSE country END,
	  asn=CASE WHEN ?>0 THEN ? ELSE asn END,
	  as_org=CASE WHEN ?<>'' THEN ? ELSE as_org END,
	  ip_type=CASE WHEN ?<>'' THEN ? ELSE ip_type END,
	  ip_type_conf=CASE WHEN ?<>'' THEN ? ELSE ip_type_conf END,
	  ip_type_src=CASE WHEN ?<>'' THEN ? ELSE ip_type_src END,
	  reg_country=CASE WHEN ?<>'' THEN ? ELSE reg_country END,
	  native=CASE WHEN ?<>'' THEN ? ELSE native END,
	  checks=checks+1, successes=successes+?, history=?, success_rate=?, consec_fail=?, last_error=?,
	  archived=?, archived_at=CASE WHEN ?=1 THEN ? ELSE archived_at END
	  WHERE id=?`)
	if err != nil {
		return err
	}
	defer upd.Close()
	for _, u := range ups {
		if u.Delete {
			if _, err := tx.Exec(`DELETE FROM proxies WHERE id=?`, u.ID); err != nil {
				return err
			}
			if _, err := tx.Exec(`DELETE FROM proxy_sources WHERE proxy_id=?`, u.ID); err != nil {
				return err
			}
			continue
		}
		ok := b2i(u.OK)
		ar := b2i(u.Archive)
		if _, err := upd.Exec(u.Now, u.NextCheckAt, ok, u.Now, ok, ok, u.LatencyMs, u.ExitIP, u.ExitIP, u.Country, u.Country,
			u.ASN, u.ASN, u.ASOrg, u.ASOrg,
			u.IPType, u.IPType, u.IPType, u.IPTypeConf, u.IPType, u.IPTypeSrc, u.IPType, u.RegCountry, u.IPType, u.Native, ok, u.History, u.SuccessRate, u.ConsecFail, u.Err, ar, ar, u.Now, u.ID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// RecheckIDs 让指定代理（为空则全部未归档代理）立即重新检测。
func (s *Store) RecheckIDs(ids []int64) (int64, error) {
	if len(ids) == 0 {
		res, err := s.w.Exec(`UPDATE proxies SET next_check_at=0 WHERE archived=0`)
		if err != nil {
			return 0, err
		}
		return res.RowsAffected()
	}
	q, args := inInt(ids)
	res, err := s.w.Exec(`UPDATE proxies SET next_check_at=0, archived=0, consec_fail=CASE WHEN archived=1 THEN 0 ELSE consec_fail END WHERE id IN (`+q+`)`, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// DeleteProxies 删除代理。
func (s *Store) DeleteProxies(ids []int64) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	q, args := inInt(ids)
	tx, err := s.w.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	res, err := tx.Exec(`DELETE FROM proxies WHERE id IN (`+q+`)`, args...)
	if err != nil {
		return 0, err
	}
	if _, err := tx.Exec(`DELETE FROM proxy_sources WHERE proxy_id IN (`+q+`)`, args...); err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, tx.Commit()
}

// SetSpeed 写入测速结果。
func (s *Store) SetSpeed(id int64, kbps float64) error {
	_, err := s.w.Exec(`UPDATE proxies SET speed_kbps=?, speed_at=? WHERE id=?`, kbps, time.Now().Unix(), id)
	return err
}

// Cleanup 删除长期归档、且已不被任何源列出的代理。
func (s *Store) Cleanup(keep time.Duration) (int64, error) {
	cut := time.Now().Add(-keep).Unix()
	tx, err := s.w.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	res, err := tx.Exec(`DELETE FROM proxies WHERE (archived=1 AND archived_at<? AND last_seen<?)
	  OR (alive=0 AND last_seen<? AND NOT EXISTS(SELECT 1 FROM proxy_sources ps WHERE ps.proxy_id=proxies.id))`, cut, cut, cut)
	if err != nil {
		return 0, err
	}
	if _, err := tx.Exec(`DELETE FROM proxy_sources WHERE NOT EXISTS(SELECT 1 FROM proxies p WHERE p.id=proxy_sources.proxy_id)`); err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, tx.Commit()
}

// MissingGeo 返回尚未填国家信息的代理（用于离线库加载后回填）。
func (s *Store) MissingGeo(limit int) (map[int64]string, error) {
	rows, err := s.r.Query(`SELECT id, CASE WHEN exit_ip<>'' THEN exit_ip ELSE host END FROM proxies WHERE country='' AND archived=0 LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]string{}
	for rows.Next() {
		var id int64
		var h string
		if err := rows.Scan(&id, &h); err != nil {
			return nil, err
		}
		out[id] = h
	}
	return out, rows.Err()
}

// GeoRow 回填数据。
type GeoRow struct {
	ID      int64
	Country string
	ASN     uint
	ASOrg   string
}

// SetGeo 批量回填国家/ASN。没查到的写 "-" 避免反复查询。
func (s *Store) SetGeo(rows []GeoRow) error {
	tx, err := s.w.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	st, err := tx.Prepare(`UPDATE proxies SET country=?, asn=?, as_org=? WHERE id=?`)
	if err != nil {
		return err
	}
	defer st.Close()
	for _, r := range rows {
		if _, err := st.Exec(r.Country, r.ASN, r.ASOrg, r.ID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// TypeRow 是待分类代理的快照。
type TypeRow struct {
	ID      int64
	IP      string
	Country string
	ASN     uint
	ASOrg   string
}

// MissingIPType 返回尚未分类的代理（ip_type 为空），afterID 用于分页。
func (s *Store) MissingIPType(afterID int64, limit int) ([]TypeRow, error) {
	rows, err := s.r.Query(`SELECT id, CASE WHEN exit_ip<>'' THEN exit_ip ELSE host END, country, asn, as_org FROM proxies
	  WHERE ip_type='' AND archived=0 AND id>? ORDER BY id LIMIT ?`, afterID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TypeRow
	for rows.Next() {
		var r TypeRow
		if err := rows.Scan(&r.ID, &r.IP, &r.Country, &r.ASN, &r.ASOrg); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// TypeUpdate 是一条分类结果。
type TypeUpdate struct {
	ID         int64
	IPType     string
	Conf       int
	Src        string
	RegCountry string
	Native     int
}

// SetIPTypes 批量写入分类结果。
func (s *Store) SetIPTypes(ups []TypeUpdate) error {
	if len(ups) == 0 {
		return nil
	}
	tx, err := s.w.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	st, err := tx.Prepare(`UPDATE proxies SET ip_type=?, ip_type_conf=?, ip_type_src=?, reg_country=?, native=? WHERE id=?`)
	if err != nil {
		return err
	}
	defer st.Close()
	for _, u := range ups {
		if _, err := st.Exec(u.IPType, u.Conf, u.Src, u.RegCountry, u.Native, u.ID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ResetIPTypes 清空全部分类结果，等待回填重新计算（数据集更新后调用）。
func (s *Store) ResetIPTypes() error {
	_, err := s.w.Exec(`UPDATE proxies SET ip_type='' WHERE archived=0`)
	return err
}

// ---------- API keys ----------

// APIKey 是一个 API 密钥（只保存哈希）。
type APIKey struct {
	ID         int64  `json:"id"`
	Label      string `json:"label"`
	Prefix     string `json:"prefix"`
	CreatedAt  int64  `json:"created_at"`
	LastUsedAt int64  `json:"last_used_at"`
	Uses       int64  `json:"uses"`
	Revoked    bool   `json:"revoked"`
}

// HashKey 计算密钥哈希。
func HashKey(k string) string {
	h := sha256.Sum256([]byte(k))
	return hex.EncodeToString(h[:])
}

// NewKeyString 生成随机密钥。
func NewKeyString() string {
	b := make([]byte, 20)
	_, _ = rand.Read(b)
	return "ppk_" + hex.EncodeToString(b)
}

func keyPrefix(k string) string {
	if len(k) > 10 {
		return k[:10] + "…"
	}
	return k
}

// CreateKey 新建密钥并返回明文（只在此时可见）。
func (s *Store) CreateKey(label string) (APIKey, string, error) {
	k := NewKeyString()
	ak, err := s.insertKey(label, k)
	return ak, k, err
}

func (s *Store) insertKey(label, k string) (APIKey, error) {
	now := time.Now().Unix()
	res, err := s.w.Exec(`INSERT INTO api_keys(label,key_hash,prefix,created_at) VALUES(?,?,?,?)`, label, HashKey(k), keyPrefix(k), now)
	if err != nil {
		return APIKey{}, err
	}
	id, _ := res.LastInsertId()
	return APIKey{ID: id, Label: label, Prefix: keyPrefix(k), CreatedAt: now}, nil
}

// EnsureKey 确保给定明文密钥存在且有效（用于 API_KEY 环境变量）。
func (s *Store) EnsureKey(label, k string) error {
	h := HashKey(k)
	res, err := s.w.Exec(`UPDATE api_keys SET revoked=0 WHERE key_hash=?`, h)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		return nil
	}
	_, err = s.insertKey(label, k)
	return err
}

// ListKeys 列出密钥。
func (s *Store) ListKeys() ([]APIKey, error) {
	rows, err := s.r.Query(`SELECT id,label,prefix,created_at,last_used_at,uses,revoked FROM api_keys ORDER BY revoked, id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []APIKey
	for rows.Next() {
		var k APIKey
		var rv int
		if err := rows.Scan(&k.ID, &k.Label, &k.Prefix, &k.CreatedAt, &k.LastUsedAt, &k.Uses, &rv); err != nil {
			return nil, err
		}
		k.Revoked = rv == 1
		out = append(out, k)
	}
	return out, rows.Err()
}

// RevokeKey 吊销密钥。
func (s *Store) RevokeKey(id int64) error {
	_, err := s.w.Exec(`UPDATE api_keys SET revoked=1 WHERE id=?`, id)
	return err
}

// DeleteKey 彻底删除密钥。
func (s *Store) DeleteKey(id int64) error {
	_, err := s.w.Exec(`DELETE FROM api_keys WHERE id=?`, id)
	return err
}

// RenameKey 修改备注。
func (s *Store) RenameKey(id int64, label string) error {
	_, err := s.w.Exec(`UPDATE api_keys SET label=? WHERE id=?`, label, id)
	return err
}

// LookupKey 校验密钥，返回 id。
func (s *Store) LookupKey(k string) (int64, bool) {
	var id int64
	err := s.r.QueryRow(`SELECT id FROM api_keys WHERE key_hash=? AND revoked=0`, HashKey(k)).Scan(&id)
	return id, err == nil
}

// TouchKey 记录使用。
func (s *Store) TouchKey(id int64, uses int64) {
	_, _ = s.w.Exec(`UPDATE api_keys SET last_used_at=?, uses=uses+? WHERE id=?`, time.Now().Unix(), uses, id)
}

// ---------- helpers ----------

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func inInt(ids []int64) (string, []any) {
	ph := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		ph[i] = "?"
		args[i] = id
	}
	return strings.Join(ph, ","), args
}

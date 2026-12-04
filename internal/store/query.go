package store

import (
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Sakuralaaa/proxy-pool-panel/internal/proxy"
)

// Filter 是代理查询条件，后台与公开 API 共用。
type Filter struct {
	Protocols     []string
	Countries     []string
	ExcludeCC     []string
	MaxLatency    int
	MinSuccess    float64
	MinSpeed      float64
	AliveOnly     bool
	Archived      string // "" 不含归档 | "only" 仅归档 | "all" 全部
	SourceIDs     []int64
	SourceNames   []string
	CheckedWithin time.Duration
	Search        string
	IPTypes       []string // residential / datacenter / mobile / unknown
	Native        string   // "" 不限 | "1" 原生 | "0" 广播 | "unknown" 未知
	IDs           []int64
	Sort          string
	Desc          bool
	Random        bool
	Limit         int
	Offset        int
}

func splitCSV(v string) []string {
	var out []string
	for _, p := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' || r == ';' }) {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// ParseDuration 支持 "30m"/"2h"/"1d" 以及纯数字（秒）。
func ParseDuration(v string) time.Duration {
	v = strings.TrimSpace(strings.ToLower(v))
	if v == "" {
		return 0
	}
	if n, err := strconv.Atoi(v); err == nil {
		return time.Duration(n) * time.Second
	}
	if d, ok := strings.CutSuffix(v, "d"); ok {
		if n, err := strconv.Atoi(d); err == nil {
			return time.Duration(n) * 24 * time.Hour
		}
	}
	d, _ := time.ParseDuration(v)
	return d
}

// ParseFilter 从 URL 参数解析过滤条件。aliveDefault 为 alive 参数缺省时的取值。
func ParseFilter(q url.Values, aliveDefault bool) Filter {
	f := Filter{AliveOnly: aliveDefault}
	for _, p := range splitCSV(q.Get("protocol")) {
		if n := proxy.NormalizeScheme(p); n != "" {
			f.Protocols = append(f.Protocols, n)
		}
	}
	for _, c := range splitCSV(q.Get("country")) {
		c = strings.ToUpper(c)
		if strings.HasPrefix(c, "!") || strings.HasPrefix(c, "-") {
			f.ExcludeCC = append(f.ExcludeCC, c[1:])
		} else {
			f.Countries = append(f.Countries, c)
		}
	}
	for _, c := range splitCSV(q.Get("exclude_country")) {
		f.ExcludeCC = append(f.ExcludeCC, strings.ToUpper(c))
	}
	f.MaxLatency, _ = strconv.Atoi(q.Get("max_latency"))
	if v, err := strconv.ParseFloat(q.Get("min_success"), 64); err == nil {
		if v > 1 { // 允许写 60 表示 60%
			v /= 100
		}
		f.MinSuccess = v
	}
	if v, err := strconv.ParseFloat(q.Get("min_speed"), 64); err == nil {
		f.MinSpeed = v
	}
	switch strings.ToLower(q.Get("alive")) {
	case "1", "true", "yes", "on":
		f.AliveOnly = true
	case "0", "false", "no", "off", "all":
		f.AliveOnly = false
	}
	switch q.Get("archived") {
	case "only", "1":
		f.Archived = "only"
	case "all":
		f.Archived = "all"
	}
	for _, s := range splitCSV(q.Get("source")) {
		if id, err := strconv.ParseInt(s, 10, 64); err == nil {
			f.SourceIDs = append(f.SourceIDs, id)
		} else {
			f.SourceNames = append(f.SourceNames, s)
		}
	}
	seen := map[string]bool{}
	for _, t := range splitCSV(q.Get("ip_type")) {
		if n, ok := normIPType(t); ok && !seen[n] {
			seen[n] = true
			f.IPTypes = append(f.IPTypes, n)
		}
	}
	switch strings.ToLower(strings.TrimSpace(q.Get("native"))) {
	case "1", "true", "yes", "native", "原生":
		f.Native = "1"
	case "0", "false", "no", "broadcast", "广播":
		f.Native = "0"
	case "-1", "unknown", "未知":
		f.Native = "unknown"
	}
	f.CheckedWithin = ParseDuration(q.Get("checked_within"))
	f.Search = strings.TrimSpace(q.Get("q"))
	f.Sort = q.Get("sort")
	f.Desc = strings.EqualFold(q.Get("order"), "desc")
	f.Limit, _ = strconv.Atoi(q.Get("limit"))
	f.Offset, _ = strconv.Atoi(q.Get("offset"))
	if f.Limit < 0 {
		f.Limit = 0
	}
	if f.Offset < 0 {
		f.Offset = 0
	}
	return f
}

// normIPType 规范化类型名（接受中文与常见别名）。与 iptype.ValidType 保持一致，避免包循环依赖。
func normIPType(s string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "residential", "res", "isp", "home", "broadband", "家宽", "住宅":
		return "residential", true
	case "datacenter", "dc", "hosting", "idc", "机房", "数据中心":
		return "datacenter", true
	case "mobile", "cellular", "mob", "移动", "蜂窝":
		return "mobile", true
	case "unknown", "none", "未知":
		return "unknown", true
	}
	return "", false
}

func placeholders(n int) string {
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}

// Where 生成 WHERE 子句与参数。
func (f Filter) Where() (string, []any) {
	var conds []string
	var args []any
	switch f.Archived {
	case "only":
		conds = append(conds, "p.archived=1")
	case "all":
	default:
		conds = append(conds, "p.archived=0")
	}
	if f.AliveOnly {
		conds = append(conds, "p.alive=1")
	}
	if len(f.Protocols) > 0 {
		conds = append(conds, "p.protocol IN ("+placeholders(len(f.Protocols))+")")
		for _, v := range f.Protocols {
			args = append(args, v)
		}
	}
	if len(f.Countries) > 0 {
		conds = append(conds, "p.country IN ("+placeholders(len(f.Countries))+")")
		for _, v := range f.Countries {
			args = append(args, v)
		}
	}
	if len(f.ExcludeCC) > 0 {
		conds = append(conds, "p.country NOT IN ("+placeholders(len(f.ExcludeCC))+")")
		for _, v := range f.ExcludeCC {
			args = append(args, v)
		}
	}
	if f.MaxLatency > 0 {
		conds = append(conds, "p.latency_ms>0 AND p.latency_ms<=?")
		args = append(args, f.MaxLatency)
	}
	if f.MinSuccess > 0 {
		conds = append(conds, "p.success_rate>=?")
		args = append(args, f.MinSuccess-1e-9)
	}
	if f.MinSpeed > 0 {
		conds = append(conds, "p.speed_kbps>=?")
		args = append(args, f.MinSpeed)
	}
	if f.CheckedWithin > 0 {
		conds = append(conds, "p.last_check_at>=?")
		args = append(args, time.Now().Add(-f.CheckedWithin).Unix())
	}
	if len(f.SourceIDs) > 0 || len(f.SourceNames) > 0 {
		var sc []string
		if len(f.SourceIDs) > 0 {
			sc = append(sc, "ps.source_id IN ("+placeholders(len(f.SourceIDs))+")")
			for _, v := range f.SourceIDs {
				args = append(args, v)
			}
		}
		if len(f.SourceNames) > 0 {
			sc = append(sc, "ps.source_id IN (SELECT id FROM sources WHERE name IN ("+placeholders(len(f.SourceNames))+"))")
			for _, v := range f.SourceNames {
				args = append(args, v)
			}
		}
		conds = append(conds, "EXISTS(SELECT 1 FROM proxy_sources ps WHERE ps.proxy_id=p.id AND ("+strings.Join(sc, " OR ")+"))")
	}
	if len(f.IPTypes) > 0 {
		var tc []string
		var named []string
		for _, t := range f.IPTypes {
			if t == "unknown" {
				tc = append(tc, "p.ip_type IN ('unknown','')")
			} else {
				named = append(named, t)
			}
		}
		if len(named) > 0 {
			tc = append(tc, "p.ip_type IN ("+placeholders(len(named))+")")
			for _, v := range named {
				args = append(args, v)
			}
		}
		conds = append(conds, "("+strings.Join(tc, " OR ")+")")
	}
	switch f.Native {
	case "1":
		conds = append(conds, "p.native=1")
	case "0":
		conds = append(conds, "p.native=0")
	case "unknown":
		conds = append(conds, "p.native NOT IN (0,1)")
	}
	if len(f.IDs) > 0 {
		conds = append(conds, "p.id IN ("+placeholders(len(f.IDs))+")")
		for _, v := range f.IDs {
			args = append(args, v)
		}
	}
	if f.Search != "" {
		conds = append(conds, "(p.host LIKE ? OR p.exit_ip LIKE ? OR p.as_org LIKE ?)")
		like := "%" + f.Search + "%"
		args = append(args, like, like, like)
	}
	if len(conds) == 0 {
		return "1=1", args
	}
	return strings.Join(conds, " AND "), args
}

// OrderBy 生成排序子句（白名单）。
func (f Filter) OrderBy() string {
	if f.Random {
		return "RANDOM()"
	}
	dir := "ASC"
	if f.Desc {
		dir = "DESC"
	}
	switch f.Sort {
	case "success":
		return "p.success_rate " + dir + ", p.latency_ms ASC"
	case "last_check":
		return "p.last_check_at " + dir
	case "speed":
		return "p.speed_kbps " + dir
	case "country":
		return "p.country " + dir + ", p.latency_ms ASC"
	case "first_seen":
		return "p.first_seen " + dir
	case "fails":
		return "p.consec_fail " + dir
	case "ip_type":
		return "p.ip_type " + dir + ", p.native DESC, p.latency_ms ASC"
	case "host":
		return "p.host " + dir + ", p.port " + dir
	case "sources":
		return "src_count " + dir
	default: // latency：存活且有延迟的排前
		return "p.alive DESC, CASE WHEN p.latency_ms=0 THEN 1 ELSE 0 END, p.latency_ms " + dir
	}
}

// Item 是对外输出的代理。
type Item struct {
	ID          int64    `json:"id"`
	Protocol    string   `json:"protocol"`
	Host        string   `json:"host"`
	Port        int      `json:"port"`
	Username    string   `json:"username,omitempty"`
	Password    string   `json:"password,omitempty"`
	URL         string   `json:"url"`
	Alive       bool     `json:"alive"`
	LatencyMs   int      `json:"latency_ms"`
	ExitIP      string   `json:"exit_ip"`
	Country     string   `json:"country"`
	ASN         uint     `json:"asn"`
	ASOrg       string   `json:"as_org"`
	IPType      string   `json:"ip_type"`            // residential / datacenter / mobile / unknown
	IPTypeConf  int      `json:"ip_type_confidence"` // 0-100
	IPTypeSrc   string   `json:"ip_type_source,omitempty"`
	RegCountry  string   `json:"reg_country"`
	Native      *bool    `json:"native"` // true 原生 / false 广播 / null 未知
	SuccessRate float64  `json:"success_rate"`
	History     string   `json:"history"`
	Checks      int      `json:"checks"`
	ConsecFail  int      `json:"consec_fail"`
	LastCheckAt int64    `json:"last_check_at"`
	LastOKAt    int64    `json:"last_ok_at"`
	FirstSeen   int64    `json:"first_seen"`
	LastSeen    int64    `json:"last_seen"`
	SpeedKBps   float64  `json:"speed_kbps"`
	SpeedAt     int64    `json:"speed_at"`
	LastError   string   `json:"last_error,omitempty"`
	Archived    bool     `json:"archived"`
	Sources     []string `json:"sources"`
}

// Proxy 转换为 proxy.Proxy。
func (it Item) Proxy() proxy.Proxy {
	return proxy.Proxy{Protocol: it.Protocol, Host: it.Host, Port: it.Port, User: it.Username, Pass: it.Password}
}

const itemCols = `p.id,p.protocol,p.host,p.port,p.username,p.password,p.alive,p.latency_ms,p.exit_ip,p.country,p.asn,p.as_org,p.ip_type,p.ip_type_conf,p.ip_type_src,p.reg_country,p.native,
 p.success_rate,p.history,p.checks,p.consec_fail,p.last_check_at,p.last_ok_at,p.first_seen,p.last_seen,p.speed_kbps,p.speed_at,p.last_error,p.archived,
 (SELECT group_concat(s.name, char(31)) FROM proxy_sources ps JOIN sources s ON s.id=ps.source_id WHERE ps.proxy_id=p.id) AS srcs,
 (SELECT COUNT(*) FROM proxy_sources ps WHERE ps.proxy_id=p.id) AS src_count`

// QueryProxies 按条件查询，返回总数与当前页。
func (s *Store) QueryProxies(f Filter, withTotal bool) ([]Item, int, error) {
	where, args := f.Where()
	total := 0
	if withTotal {
		if err := s.r.QueryRow(`SELECT COUNT(*) FROM proxies p WHERE `+where, args...).Scan(&total); err != nil {
			return nil, 0, err
		}
	}
	q := `SELECT ` + itemCols + ` FROM proxies p WHERE ` + where + ` ORDER BY ` + f.OrderBy()
	qargs := append([]any{}, args...)
	if f.Limit > 0 {
		q += ` LIMIT ? OFFSET ?`
		qargs = append(qargs, f.Limit, f.Offset)
	}
	rows, err := s.r.Query(q, qargs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []Item
	for rows.Next() {
		var it Item
		var alive, arch, srcCount, native int
		var srcs *string
		if err := rows.Scan(&it.ID, &it.Protocol, &it.Host, &it.Port, &it.Username, &it.Password, &alive, &it.LatencyMs, &it.ExitIP, &it.Country, &it.ASN, &it.ASOrg,
			&it.IPType, &it.IPTypeConf, &it.IPTypeSrc, &it.RegCountry, &native,
			&it.SuccessRate, &it.History, &it.Checks, &it.ConsecFail, &it.LastCheckAt, &it.LastOKAt, &it.FirstSeen, &it.LastSeen, &it.SpeedKBps, &it.SpeedAt, &it.LastError, &arch,
			&srcs, &srcCount); err != nil {
			return nil, 0, err
		}
		it.Alive, it.Archived = alive == 1, arch == 1
		if it.IPType == "" {
			it.IPType = "unknown"
		}
		if native == 0 || native == 1 {
			b := native == 1
			it.Native = &b
		}
		if it.Country == "-" {
			it.Country = ""
		}
		it.Sources = []string{}
		if srcs != nil && *srcs != "" {
			it.Sources = strings.Split(*srcs, "\x1f")
		}
		it.URL = it.Proxy().URL()
		out = append(out, it)
	}
	if !withTotal {
		total = len(out)
	}
	return out, total, rows.Err()
}

// ---------- stats ----------

// Stats 是概览统计。
type Stats struct {
	Total       int            `json:"total"`
	Alive       int            `json:"alive"`
	Archived    int            `json:"archived"`
	Unchecked   int            `json:"unchecked"`
	Due         int            `json:"due"`
	LastCheckAt int64          `json:"last_check_at"`
	LastFetchAt int64          `json:"last_fetch_at"`
	AvgLatency  int            `json:"avg_latency"`
	ByProtocol  []KV           `json:"by_protocol"`
	ByCountry   []KV           `json:"by_country"`
	LatencyHist []KV           `json:"latency_hist"`
	BySource    []SourceStat   `json:"by_source"`
	ByIPType    []KV           `json:"by_ip_type"` // count=全部，alive=存活
	ByNative    []KV           `json:"by_native"`
	Extra       map[string]any `json:"extra,omitempty"`
}

// KV 是一个统计项。
type KV struct {
	Key   string `json:"key"`
	Count int    `json:"count"`
	Alive int    `json:"alive,omitempty"`
}

// SourceStat 是按源统计。
type SourceStat struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
	Listed  int    `json:"listed"`
	Alive   int    `json:"alive"`
}

// GetStats 计算概览统计。
func (s *Store) GetStats() (Stats, error) {
	var st Stats
	now := time.Now().Unix()
	err := s.r.QueryRow(`SELECT
	  COALESCE(SUM(CASE WHEN archived=0 THEN 1 ELSE 0 END),0),
	  COALESCE(SUM(CASE WHEN archived=0 AND alive=1 THEN 1 ELSE 0 END),0),
	  COALESCE(SUM(CASE WHEN archived=1 THEN 1 ELSE 0 END),0),
	  COALESCE(SUM(CASE WHEN archived=0 AND last_check_at=0 THEN 1 ELSE 0 END),0),
	  COALESCE(SUM(CASE WHEN archived=0 AND next_check_at<=? THEN 1 ELSE 0 END),0),
	  COALESCE(MAX(last_check_at),0),
	  COALESCE(CAST(AVG(CASE WHEN archived=0 AND alive=1 THEN latency_ms END) AS INTEGER),0)
	  FROM proxies`, now).Scan(&st.Total, &st.Alive, &st.Archived, &st.Unchecked, &st.Due, &st.LastCheckAt, &st.AvgLatency)
	if err != nil {
		return st, err
	}
	_ = s.r.QueryRow(`SELECT COALESCE(MAX(last_fetch_at),0) FROM sources`).Scan(&st.LastFetchAt)

	kv := func(q string, args ...any) []KV {
		rows, err := s.r.Query(q, args...)
		if err != nil {
			return nil
		}
		defer rows.Close()
		var out []KV
		for rows.Next() {
			var k KV
			if rows.Scan(&k.Key, &k.Count, &k.Alive) == nil {
				out = append(out, k)
			}
		}
		return out
	}
	st.ByProtocol = kv(`SELECT protocol, COUNT(*), SUM(alive) FROM proxies WHERE archived=0 GROUP BY protocol ORDER BY 2 DESC`)
	st.ByCountry = kv(`SELECT CASE WHEN country IN ('','-') THEN '未知' ELSE country END AS c, SUM(alive), SUM(alive) FROM proxies WHERE archived=0 AND alive=1 GROUP BY c ORDER BY 2 DESC LIMIT 20`)
	st.LatencyHist = kv(`SELECT b, COUNT(*), 0 FROM (SELECT CASE
	    WHEN latency_ms<300 THEN '0' WHEN latency_ms<600 THEN '1' WHEN latency_ms<1000 THEN '2'
	    WHEN latency_ms<2000 THEN '3' WHEN latency_ms<5000 THEN '4' ELSE '5' END AS b
	  FROM proxies WHERE archived=0 AND alive=1) GROUP BY b ORDER BY b`)
	labels := []string{"<300ms", "300-600", "600-1000", "1-2s", "2-5s", ">5s"}
	full := make([]KV, len(labels))
	for i, l := range labels {
		full[i] = KV{Key: l}
	}
	for _, k := range st.LatencyHist {
		if i, err := strconv.Atoi(k.Key); err == nil && i < len(full) {
			full[i].Count = k.Count
		}
	}
	st.LatencyHist = full

	st.ByIPType = kv(`SELECT CASE WHEN ip_type='' THEN 'unknown' ELSE ip_type END AS t, COUNT(*), COALESCE(SUM(alive),0) FROM proxies WHERE archived=0 GROUP BY t`)
	st.ByIPType = fillKV(st.ByIPType, []string{"residential", "datacenter", "mobile", "unknown"})
	st.ByNative = kv(`SELECT CASE native WHEN 1 THEN 'native' WHEN 0 THEN 'broadcast' ELSE 'unknown' END AS t, COUNT(*), COALESCE(SUM(alive),0) FROM proxies WHERE archived=0 GROUP BY t`)
	st.ByNative = fillKV(st.ByNative, []string{"native", "broadcast", "unknown"})

	if srcs, err := s.ListSources(); err == nil {
		for _, x := range srcs {
			st.BySource = append(st.BySource, SourceStat{ID: x.ID, Name: x.Name, Enabled: x.Enabled, Listed: x.Listed, Alive: x.Alive})
		}
	}
	return st, nil
}

// fillKV 按固定顺序输出，缺失的键补 0。
func fillKV(in []KV, keys []string) []KV {
	m := map[string]KV{}
	for _, k := range in {
		m[k.Key] = k
	}
	out := make([]KV, 0, len(keys))
	for _, k := range keys {
		v := m[k]
		v.Key = k
		out = append(out, v)
	}
	return out
}

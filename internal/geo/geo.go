// Package geo 使用 DB-IP Lite 离线库（CC BY 4.0，无需许可证密钥）查询国家与 ASN。
// 启动时下载（若本地不存在或超过 30 天），之后每天检查一次是否需要按月更新；下载失败时降级为不显示国家/ASN。
package geo

import (
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/oschwald/maxminddb-golang"
)

// DB 封装国家库与 ASN 库。
type DB struct {
	dir        string
	countryURL string
	asnURL     string
	mu         sync.RWMutex
	country    *maxminddb.Reader
	asn        *maxminddb.Reader
	status     Status
}

// Status 是离线库状态。
type Status struct {
	CountryLoaded bool   `json:"country_loaded"`
	ASNLoaded     bool   `json:"asn_loaded"`
	CountryDate   int64  `json:"country_date"`
	ASNDate       int64  `json:"asn_date"`
	LastError     string `json:"last_error,omitempty"`
	Source        string `json:"source"`
}

// New 创建实例。countryURL/asnURL 为空时使用 DB-IP 官方免费地址（按当月自动拼接）。
func New(dir, countryURL, asnURL string) *DB {
	return &DB{dir: dir, countryURL: countryURL, asnURL: asnURL, status: Status{Source: "DB-IP Lite (CC BY 4.0)"}}
}

// Status 返回当前状态。
func (g *DB) Status() Status {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.status
}

// Loaded 是否已加载任一库。
func (g *DB) Loaded() bool {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.country != nil || g.asn != nil
}

// Lookup 查询 IP 的国家代码、ASN、组织。
func (g *DB) Lookup(ipStr string) (cc string, asn uint, org string) {
	ip := net.ParseIP(ipStr)
	if ip == nil {
		return "", 0, ""
	}
	g.mu.RLock()
	defer g.mu.RUnlock()
	if g.country != nil {
		var rec struct {
			Country struct {
				ISOCode string `maxminddb:"iso_code"`
			} `maxminddb:"country"`
		}
		if g.country.Lookup(ip, &rec) == nil {
			cc = rec.Country.ISOCode
		}
	}
	if g.asn != nil {
		var rec struct {
			Number uint   `maxminddb:"autonomous_system_number"`
			Org    string `maxminddb:"autonomous_system_organization"`
		}
		if g.asn.Lookup(ip, &rec) == nil {
			asn, org = rec.Number, rec.Org
		}
	}
	return
}

func (g *DB) path(kind string) string { return filepath.Join(g.dir, "dbip-"+kind+"-lite.mmdb") }

// Ensure 加载本地库，必要时下载。返回是否有库被（重新）加载。
func (g *DB) Ensure(ctx context.Context) bool {
	_ = os.MkdirAll(g.dir, 0o755)
	changed := false
	var errs []string
	for _, kind := range []string{"country", "asn"} {
		p := g.path(kind)
		fi, err := os.Stat(p)
		stale := err != nil || time.Since(fi.ModTime()) > 30*24*time.Hour
		if stale {
			if err := g.download(ctx, kind, p); err != nil {
				errs = append(errs, kind+": "+err.Error())
				slog.Warn("下载离线 IP 库失败", "kind", kind, "err", err)
			}
		}
		g.mu.RLock()
		loaded := (kind == "country" && g.country != nil) || (kind == "asn" && g.asn != nil)
		g.mu.RUnlock()
		if !loaded || stale {
			if g.open(kind, p) {
				changed = true
			}
		}
	}
	g.mu.Lock()
	g.status.LastError = strings.Join(errs, "; ")
	g.mu.Unlock()
	return changed
}

func (g *DB) open(kind, p string) bool {
	r, err := maxminddb.Open(p)
	if err != nil {
		return false
	}
	fi, _ := os.Stat(p)
	g.mu.Lock()
	defer g.mu.Unlock()
	switch kind {
	case "country":
		if g.country != nil {
			g.country.Close()
		}
		g.country = r
		g.status.CountryLoaded = true
		if fi != nil {
			g.status.CountryDate = fi.ModTime().Unix()
		}
	case "asn":
		if g.asn != nil {
			g.asn.Close()
		}
		g.asn = r
		g.status.ASNLoaded = true
		if fi != nil {
			g.status.ASNDate = fi.ModTime().Unix()
		}
	}
	return true
}

func (g *DB) candidates(kind string) []string {
	if kind == "country" && g.countryURL != "" {
		return []string{g.countryURL}
	}
	if kind == "asn" && g.asnURL != "" {
		return []string{g.asnURL}
	}
	now := time.Now().UTC()
	var out []string
	for _, t := range []time.Time{now, now.AddDate(0, -1, 0), now.AddDate(0, -2, 0)} {
		out = append(out, fmt.Sprintf("https://download.db-ip.com/free/dbip-%s-lite-%s.mmdb.gz", kind, t.Format("2006-01")))
	}
	return out
}

func (g *DB) download(ctx context.Context, kind, dst string) error {
	var lastErr error
	for _, u := range g.candidates(kind) {
		if err := fetchMMDB(ctx, u, dst); err != nil {
			lastErr = err
			continue
		}
		slog.Info("离线 IP 库已更新", "kind", kind, "url", u)
		return nil
	}
	return lastErr
}

func fetchMMDB(ctx context.Context, u, dst string) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "proxy-pool-panel")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("%s 返回 %d", u, resp.StatusCode)
	}
	var r io.Reader = resp.Body
	if strings.HasSuffix(strings.SplitN(u, "?", 2)[0], ".gz") {
		gz, err := gzip.NewReader(resp.Body)
		if err != nil {
			return err
		}
		defer gz.Close()
		r = gz
	}
	tmp := dst + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, io.LimitReader(r, 512<<20)); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	f.Close()
	// 校验能否打开
	rd, err := maxminddb.Open(tmp)
	if err != nil {
		os.Remove(tmp)
		return fmt.Errorf("库文件无效: %w", err)
	}
	rd.Close()
	return os.Rename(tmp, dst)
}

// Loop 每 24 小时检查一次是否需要更新；onReload 在库被重新加载后回调。
func (g *DB) Loop(ctx context.Context, enabled func() bool, onReload func()) {
	run := func() {
		if !enabled() {
			return
		}
		if g.Ensure(ctx) && onReload != nil {
			onReload()
		}
	}
	run()
	t := time.NewTicker(24 * time.Hour)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			run()
		}
	}
}

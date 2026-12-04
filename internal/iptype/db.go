package iptype

import (
	"bufio"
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
)

// RefreshEvery 是列表刷新周期。
const RefreshEvery = 7 * 24 * time.Hour

type dataset struct {
	file string
	kind string // asn / cidr / rir
	name string
	urls []string
}

func gh(repo, branch, path string) []string {
	return []string{
		"https://raw.githubusercontent.com/" + repo + "/" + branch + "/" + path,
		"https://cdn.jsdelivr.net/gh/" + repo + "@" + branch + "/" + path,
	}
}

var datasets = []dataset{
	{"dc-asn-x4bnet.txt", "asn", "X4BNet/lists_vpn datacenter ASN", gh("X4BNet/lists_vpn", "main", "input/datacenter/ASN.txt")},
	{"dc-asn-badasn.csv", "asn", "brianhama/bad-asn-list", gh("brianhama/bad-asn-list", "master", "bad-asn-list.csv")},
	{"dc-v4-x4bnet.txt", "cidr", "X4BNet/lists_vpn datacenter ipv4", gh("X4BNet/lists_vpn", "main", "output/datacenter/ipv4.txt")},
	{"dc-v4-jhassine.txt", "cidr", "jhassine/server-ip-addresses", gh("jhassine/server-ip-addresses", "master", "data/datacenters.txt")},
	{"rir-arin.txt", "rir", "ARIN delegated-extended", []string{"https://ftp.arin.net/pub/stats/arin/delegated-arin-extended-latest", "https://ftp.ripe.net/pub/stats/arin/delegated-arin-extended-latest"}},
	{"rir-ripencc.txt", "rir", "RIPE NCC delegated-extended", []string{"https://ftp.ripe.net/pub/stats/ripencc/delegated-ripencc-extended-latest", "https://ftp.apnic.net/stats/ripe-ncc/delegated-ripencc-extended-latest"}},
	{"rir-apnic.txt", "rir", "APNIC delegated-extended", []string{"https://ftp.apnic.net/stats/apnic/delegated-apnic-extended-latest", "https://ftp.ripe.net/pub/stats/apnic/delegated-apnic-extended-latest"}},
	{"rir-lacnic.txt", "rir", "LACNIC delegated-extended", []string{"https://ftp.lacnic.net/pub/stats/lacnic/delegated-lacnic-extended-latest", "https://ftp.ripe.net/pub/stats/lacnic/delegated-lacnic-extended-latest"}},
	{"rir-afrinic.txt", "rir", "AFRINIC delegated-extended", []string{"https://ftp.afrinic.net/pub/stats/afrinic/delegated-afrinic-extended-latest", "https://ftp.ripe.net/pub/stats/afrinic/delegated-afrinic-extended-latest"}},
}

// Status 是数据集状态。
type Status struct {
	Loaded    bool     `json:"loaded"`
	DCASNs    int      `json:"dc_asns"`
	DCRanges  int      `json:"dc_ranges"`
	RIRRanges int      `json:"rir_ranges"`
	UpdatedAt int64    `json:"updated_at"`
	LastError string   `json:"last_error,omitempty"`
	Sources   []string `json:"sources"`
}

// DB 持有分类所需的全部数据，并负责下载与每周刷新。
type DB struct {
	dir    string
	client *http.Client

	mu     sync.RWMutex
	lists  *Lists
	reg    *RegDB
	status Status
}

// New 创建实例；dir 为缓存目录。
func New(dir string) *DB {
	st := Status{}
	for _, d := range datasets {
		st.Sources = append(st.Sources, d.name)
	}
	return &DB{dir: dir, client: &http.Client{Timeout: 3 * time.Minute}, status: st}
}

// Status 返回状态。
func (d *DB) Status() Status {
	d.mu.RLock()
	defer d.mu.RUnlock()
	s := d.status
	s.Sources = append([]string(nil), d.status.Sources...)
	return s
}

// Ready 是否已加载任何数据（未加载时仍可用内置 ASN 与关键词分类）。
func (d *DB) Ready() bool {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.status.Loaded
}

// Classify 分类出口 IP。
func (d *DB) Classify(ipStr string, asn uint, org string) Result {
	ip := net.ParseIP(strings.TrimSpace(ipStr))
	d.mu.RLock()
	l := d.lists
	d.mu.RUnlock()
	return l.Classify(ip, asn, org)
}

// RegCountry 返回注册国家。
func (d *DB) RegCountry(ipStr string) string {
	ip := net.ParseIP(strings.TrimSpace(ipStr))
	d.mu.RLock()
	r := d.reg
	d.mu.RUnlock()
	return r.Country(ip)
}

// Ensure 下载过期（>7 天）或缺失的列表并加载。返回是否（重新）加载了数据。
func (d *DB) Ensure(ctx context.Context) bool {
	_ = os.MkdirAll(d.dir, 0o755)
	var errs []string
	refreshed := false
	for _, ds := range datasets {
		p := filepath.Join(d.dir, ds.file)
		fi, err := os.Stat(p)
		if err == nil && time.Since(fi.ModTime()) < RefreshEvery {
			continue
		}
		if err := d.download(ctx, ds, p); err != nil {
			errs = append(errs, ds.file+": "+err.Error())
			slog.Warn("下载 IP 类型数据失败，沿用旧数据", "file", ds.file, "err", err)
			continue
		}
		refreshed = true
	}
	d.mu.RLock()
	loaded := d.status.Loaded
	d.mu.RUnlock()
	changed := false
	if refreshed || !loaded {
		changed = d.load()
	}
	d.mu.Lock()
	d.status.LastError = strings.Join(errs, "; ")
	d.mu.Unlock()
	return changed
}

// load 从磁盘加载全部数据集。
func (d *DB) load() bool {
	l := &Lists{DCASN: map[uint]bool{}}
	var spans []span
	var rb regBuilder
	var newest int64
	files := 0
	for _, ds := range datasets {
		p := filepath.Join(d.dir, ds.file)
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		files++
		if fi, err := f.Stat(); err == nil && fi.ModTime().Unix() > newest {
			newest = fi.ModTime().Unix()
		}
		switch ds.kind {
		case "asn":
			parseASNList(f, l.DCASN)
		case "cidr":
			spans = parseCIDRList(f, spans)
		case "rir":
			rb.addRIR(f)
		}
		f.Close()
	}
	if files == 0 {
		return false
	}
	l.DCv4 = newRangeSet(spans)
	reg := rb.build()
	d.mu.Lock()
	d.lists, d.reg = l, reg
	d.status.Loaded = true
	d.status.DCASNs = len(l.DCASN)
	d.status.DCRanges = l.DCv4.Len()
	d.status.RIRRanges = reg.Len()
	d.status.UpdatedAt = newest
	d.mu.Unlock()
	slog.Info("IP 类型数据已加载", "dc_asns", len(l.DCASN), "dc_ranges", l.DCv4.Len(), "rir_ranges", reg.Len())
	return true
}

func (d *DB) download(ctx context.Context, ds dataset, dst string) error {
	var lastErr error
	for _, u := range ds.urls {
		if err := d.fetch(ctx, u, ds.kind, dst); err != nil {
			lastErr = err
			continue
		}
		slog.Info("IP 类型数据已更新", "file", ds.file, "url", u)
		return nil
	}
	return lastErr
}

func (d *DB) fetch(ctx context.Context, u, kind, dst string) error {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "proxy-pool-panel")
	resp, err := d.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("%s 返回 %d", u, resp.StatusCode)
	}
	tmp := dst + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(f)
	lines := 0
	r := io.LimitReader(resp.Body, 256<<20)
	if kind == "rir" {
		// 只保留 ipv4/ipv6 的 allocated/assigned 行，缩小缓存体积
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 64*1024), 1<<20)
		for sc.Scan() {
			line := sc.Text()
			if (strings.Contains(line, "|ipv4|") || strings.Contains(line, "|ipv6|")) &&
				(strings.Contains(line, "|allocated") || strings.Contains(line, "|assigned")) {
				w.WriteString(line)
				w.WriteByte('\n')
				lines++
			}
		}
		err = sc.Err()
	} else {
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 64*1024), 1<<20)
		for sc.Scan() {
			w.WriteString(sc.Text())
			w.WriteByte('\n')
			lines++
		}
		err = sc.Err()
	}
	if ferr := w.Flush(); err == nil {
		err = ferr
	}
	f.Close()
	if err == nil && lines < 10 {
		err = fmt.Errorf("%s 内容过少（%d 行）", u, lines)
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

// Loop 启动时加载/下载，之后每 12 小时检查一次是否到了每周刷新时间；onReload 在数据重新加载后回调。
func (d *DB) Loop(ctx context.Context, onReload func()) {
	run := func() {
		if d.Ensure(ctx) && onReload != nil {
			onReload()
		}
	}
	run()
	t := time.NewTicker(12 * time.Hour)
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

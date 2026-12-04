// Package pool 是后台引擎：定时抓取订阅源、调度检测、测速、离线库回填与清理。
package pool

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Sakuralaaa/proxy-pool-panel/internal/checker"
	"github.com/Sakuralaaa/proxy-pool-panel/internal/config"
	"github.com/Sakuralaaa/proxy-pool-panel/internal/geo"
	"github.com/Sakuralaaa/proxy-pool-panel/internal/iptype"
	"github.com/Sakuralaaa/proxy-pool-panel/internal/proxy"
	"github.com/Sakuralaaa/proxy-pool-panel/internal/store"
)

// Engine 后台引擎。
type Engine struct {
	st  *store.Store
	cfg *config.Manager
	geo *geo.DB
	ipt *iptype.DB

	typeMu     sync.Mutex
	running    atomic.Int64
	checksDone atomic.Int64
	checksOK   atomic.Int64
	lastCheck  atomic.Int64
	fetching   atomic.Bool
	lastFetch  atomic.Int64
	fetchNow   chan []int64
	results    chan store.CheckUpdate
	startedAt  time.Time

	speedMu  sync.Mutex
	speedJob *SpeedJob
}

// New 创建引擎。
func New(st *store.Store, cfg *config.Manager, g *geo.DB, ipt *iptype.DB) *Engine {
	return &Engine{st: st, cfg: cfg, geo: g, ipt: ipt, fetchNow: make(chan []int64, 8), results: make(chan store.CheckUpdate, 4096), startedAt: time.Now()}
}

// Run 启动所有后台循环（阻塞直到 ctx 结束）。
func (e *Engine) Run(ctx context.Context) {
	var wg sync.WaitGroup
	wg.Add(6)
	go func() { defer wg.Done(); e.writer(ctx) }()
	go func() { defer wg.Done(); e.scheduler(ctx) }()
	go func() { defer wg.Done(); e.fetchLoop(ctx) }()
	go func() { defer wg.Done(); e.cleanupLoop(ctx) }()
	go func() {
		defer wg.Done()
		e.geo.Loop(ctx, func() bool { return e.cfg.Get().GeoEnabled }, func() { e.BackfillGeo(ctx); e.BackfillIPType(ctx) })
	}()
	go func() {
		defer wg.Done()
		e.ipt.Loop(ctx, func() {
			if err := e.st.ResetIPTypes(); err != nil {
				slog.Warn("重置 IP 类型失败", "err", err)
			}
			e.BackfillIPType(ctx)
		})
	}()
	wg.Wait()
}

// RuntimeStats 是运行时状态。
type RuntimeStats struct {
	Running     int64         `json:"running"`
	ChecksDone  int64         `json:"checks_done"`
	ChecksOK    int64         `json:"checks_ok"`
	LastCheckAt int64         `json:"last_check_at"`
	Fetching    bool          `json:"fetching"`
	LastFetchAt int64         `json:"last_fetch_at"`
	NextFetchAt int64         `json:"next_fetch_at"`
	UptimeSec   int64         `json:"uptime_sec"`
	Geo         geo.Status    `json:"geo"`
	IPType      iptype.Status `json:"ip_type"`
}

// Runtime 返回运行时状态。
func (e *Engine) Runtime() RuntimeStats {
	lf := e.lastFetch.Load()
	next := int64(0)
	if lf > 0 {
		next = lf + int64(e.cfg.Get().FetchIntervalMin)*60
	}
	return RuntimeStats{
		Running: e.running.Load(), ChecksDone: e.checksDone.Load(), ChecksOK: e.checksOK.Load(),
		LastCheckAt: e.lastCheck.Load(), Fetching: e.fetching.Load(), LastFetchAt: lf, NextFetchAt: next,
		UptimeSec: int64(time.Since(e.startedAt).Seconds()), Geo: e.geo.Status(), IPType: e.ipt.Status(),
	}
}

// ---------------- 抓取 ----------------

// TriggerFetch 触发抓取；ids 为空表示全部启用的源。
func (e *Engine) TriggerFetch(ids []int64) {
	select {
	case e.fetchNow <- ids:
	default:
	}
}

func (e *Engine) fetchLoop(ctx context.Context) {
	// 启动后稍等再抓，避免和初始化抢资源
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			e.FetchAll(ctx, nil)
		case ids := <-e.fetchNow:
			e.FetchAll(ctx, ids)
		case <-t.C:
			iv := time.Duration(e.cfg.Get().FetchIntervalMin) * time.Minute
			if time.Since(time.Unix(e.lastFetch.Load(), 0)) >= iv {
				e.FetchAll(ctx, nil)
			}
		}
	}
}

// FetchAll 抓取一批源（并发 6）。
func (e *Engine) FetchAll(ctx context.Context, ids []int64) {
	if !e.fetching.CompareAndSwap(false, true) {
		return
	}
	defer e.fetching.Store(false)
	srcs, err := e.st.ListSources()
	if err != nil {
		slog.Error("读取订阅源失败", "err", err)
		return
	}
	want := map[int64]bool{}
	for _, id := range ids {
		want[id] = true
	}
	sem := make(chan struct{}, 6)
	var wg sync.WaitGroup
	total, newTotal := int64(0), int64(0)
	for _, s := range srcs {
		if len(ids) > 0 {
			if !want[s.ID] {
				continue
			}
		} else if !s.Enabled {
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(s store.Source) {
			defer wg.Done()
			defer func() { <-sem }()
			n, nn, err := e.FetchSource(ctx, s)
			atomic.AddInt64(&total, int64(n))
			atomic.AddInt64(&newTotal, int64(nn))
			if err != nil {
				slog.Warn("抓取失败", "source", s.Name, "err", err)
			}
		}(s)
	}
	wg.Wait()
	if len(ids) == 0 {
		e.lastFetch.Store(time.Now().Unix())
	}
	slog.Info("抓取完成", "listed", total, "new", newTotal)
	// 新收录的代理先按入口 IP 分类，检测拿到出口 IP 后再更新
	e.BackfillIPType(ctx)
}

// FetchSource 抓取单个源。
func (e *Engine) FetchSource(ctx context.Context, s store.Source) (int, int, error) {
	start := time.Now()
	set := e.cfg.Get()
	list, err := fetchList(ctx, s.URL, s.Protocol, time.Duration(set.FetchTimeoutSec)*time.Second)
	if err != nil {
		_ = e.st.RecordFetch(s.ID, 0, 0, err.Error(), time.Since(start))
		return 0, 0, err
	}
	nn, err := e.st.UpsertProxies(s.ID, list, time.Duration(set.ArchiveRetryHours)*time.Hour)
	if err != nil {
		_ = e.st.RecordFetch(s.ID, len(list), 0, "写入数据库失败: "+err.Error(), time.Since(start))
		return len(list), 0, err
	}
	msg := ""
	if len(list) == 0 {
		msg = "未解析到任何代理"
	}
	_ = e.st.RecordFetch(s.ID, len(list), nn, msg, time.Since(start))
	return len(list), nn, nil
}

func fetchList(ctx context.Context, u, proto string, timeout time.Duration) ([]proxy.Proxy, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; proxy-pool-panel/1.0)")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	list, _ := proxy.ParseList(io.LimitReader(resp.Body, 64<<20), proto)
	return list, nil
}

// ---------------- 检测调度 ----------------

func (e *Engine) scheduler(ctx context.Context) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		set := e.cfg.Get()
		free := int64(set.CheckConcurrency) - e.running.Load()
		if free <= 0 {
			continue
		}
		timeout := time.Duration(set.CheckTimeoutSec) * time.Second
		rows, err := e.st.LeaseDue(int(free), timeout*3+30*time.Second)
		if err != nil {
			slog.Error("调度失败", "err", err)
			continue
		}
		for _, r := range rows {
			e.running.Add(1)
			go func(r store.CheckRow) {
				defer e.running.Add(-1)
				res := checker.Check(ctx, r.Proxy, set.CheckURL, timeout)
				if ctx.Err() != nil {
					return
				}
				e.checksDone.Add(1)
				if res.OK {
					e.checksOK.Add(1)
				}
				e.lastCheck.Store(time.Now().Unix())
				e.results <- e.buildUpdate(r, res, set)
			}(r)
		}
	}
}

// NextHistory 追加一次结果到滚动历史，并返回新的历史与成功率。
func NextHistory(hist string, ok bool, size int) (string, float64) {
	c := "0"
	if ok {
		c = "1"
	}
	hist += c
	if len(hist) > size {
		hist = hist[len(hist)-size:]
	}
	n := strings.Count(hist, "1")
	return hist, float64(n) / float64(len(hist))
}

func (e *Engine) buildUpdate(r store.CheckRow, res checker.Result, set config.Settings) store.CheckUpdate {
	now := time.Now()
	u := store.CheckUpdate{ID: r.ID, Now: now.Unix(), OK: res.OK, LatencyMs: res.LatencyMs, ExitIP: res.ExitIP}
	u.History, u.SuccessRate = NextHistory(r.History, res.OK, set.HistorySize)
	if res.OK {
		u.ConsecFail = 0
		u.NextCheckAt = now.Add(time.Duration(set.RecheckAliveMin) * time.Minute).Unix()
	} else {
		u.ConsecFail = r.ConsecFail + 1
		u.Err = res.Err
		// 失效代理退避：间隔 × min(连续失败次数, 3)
		mult := u.ConsecFail
		if mult > 3 {
			mult = 3
		}
		u.NextCheckAt = now.Add(time.Duration(set.RecheckDeadMin*mult) * time.Minute).Unix()
		if u.ConsecFail >= set.MaxConsecFail {
			if set.DropMode == "delete" {
				u.Delete = true
			} else {
				u.Archive = true
			}
		}
	}
	if set.GeoEnabled && e.geo.Loaded() {
		ip := res.ExitIP
		if ip == "" {
			ip = r.Proxy.Host
		}
		u.Country, u.ASN, u.ASOrg = e.geo.Lookup(ip)
		if u.Country == "" && u.ASN == 0 {
			u.Country = "-"
		}
	}
	// 只有在 ASN 信息可用（或已关闭离线库）时才分类，否则留给回填，避免用不完整的信息覆盖旧结果
	if !set.GeoEnabled || e.geo.Loaded() {
		ip := res.ExitIP
		if ip == "" {
			ip = r.Proxy.Host
		}
		t := e.classify(ip, u.Country, u.ASN, u.ASOrg)
		u.IPType, u.IPTypeConf, u.IPTypeSrc, u.RegCountry, u.Native = t.IPType, t.Conf, t.Src, t.RegCountry, t.Native
	}
	return u
}

// classify 计算一个 IP 的类型与原生/广播属性。
func (e *Engine) classify(ip, geoCC string, asn uint, org string) store.TypeUpdate {
	r := e.ipt.Classify(ip, asn, org)
	reg := e.ipt.RegCountry(ip)
	return store.TypeUpdate{IPType: r.Type, Conf: r.Confidence, Src: r.Source, RegCountry: reg, Native: iptype.NativeOf(geoCC, reg)}
}

// BackfillIPType 为尚未分类的代理补全 ip_type / native。
func (e *Engine) BackfillIPType(ctx context.Context) {
	set := e.cfg.Get()
	if set.GeoEnabled && !e.geo.Loaded() {
		return // 等离线库就绪后由其回调触发
	}
	e.typeMu.Lock()
	defer e.typeMu.Unlock()
	var after int64
	n := 0
	for ctx.Err() == nil {
		rows, err := e.st.MissingIPType(after, 2000)
		if err != nil || len(rows) == 0 {
			break
		}
		ups := make([]store.TypeUpdate, 0, len(rows))
		for _, r := range rows {
			after = r.ID
			cc, asn, org := r.Country, r.ASN, r.ASOrg
			if e.geo.Loaded() {
				if c2, a2, o2 := e.geo.Lookup(r.IP); c2 != "" || a2 != 0 {
					cc, asn, org = c2, a2, o2
				}
			}
			if cc == "-" {
				cc = ""
			}
			t := e.classify(r.IP, cc, asn, org)
			t.ID = r.ID
			ups = append(ups, t)
		}
		if err := e.st.SetIPTypes(ups); err != nil {
			slog.Warn("写入 IP 类型失败", "err", err)
			return
		}
		n += len(ups)
	}
	if n > 0 {
		slog.Info("IP 类型回填完成", "n", n)
	}
}

func (e *Engine) writer(ctx context.Context) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	var buf []store.CheckUpdate
	flush := func() {
		if len(buf) == 0 {
			return
		}
		if err := e.st.ApplyChecks(buf); err != nil {
			slog.Error("写入检测结果失败", "err", err, "n", len(buf))
		}
		buf = buf[:0]
	}
	for {
		select {
		case <-ctx.Done():
			flush()
			return
		case u := <-e.results:
			buf = append(buf, u)
			if len(buf) >= 500 {
				flush()
			}
		case <-t.C:
			flush()
		}
	}
}

// ---------------- 清理与回填 ----------------

func (e *Engine) cleanupLoop(ctx context.Context) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			keep := time.Duration(e.cfg.Get().ArchiveKeepDays) * 24 * time.Hour
			if n, err := e.st.Cleanup(keep); err != nil {
				slog.Warn("清理失败", "err", err)
			} else if n > 0 {
				slog.Info("已清理过期代理", "n", n)
			}
		}
	}
}

// BackfillGeo 为缺少国家信息的代理回填。
func (e *Engine) BackfillGeo(ctx context.Context) {
	if !e.geo.Loaded() {
		return
	}
	for ctx.Err() == nil {
		m, err := e.st.MissingGeo(2000)
		if err != nil || len(m) == 0 {
			return
		}
		rows := make([]store.GeoRow, 0, len(m))
		for id, ip := range m {
			cc, asn, org := e.geo.Lookup(ip)
			if cc == "" {
				cc = "-"
			}
			rows = append(rows, store.GeoRow{ID: id, Country: cc, ASN: asn, ASOrg: org})
		}
		if err := e.st.SetGeo(rows); err != nil {
			return
		}
		if len(m) < 2000 {
			return
		}
	}
}

// ---------------- 测速 ----------------

// SpeedJob 是一次测速任务。
type SpeedJob struct {
	ID        int64            `json:"id"`
	Running   bool             `json:"running"`
	Total     int              `json:"total"`
	Done      int              `json:"done"`
	StartedAt int64            `json:"started_at"`
	EndedAt   int64            `json:"ended_at"`
	Results   []SpeedJobResult `json:"results"`
}

// SpeedJobResult 单条测速结果。
type SpeedJobResult struct {
	ID  int64               `json:"id"`
	URL string              `json:"url"`
	Res checker.SpeedResult `json:"result"`
}

// SpeedStatus 返回当前/最近一次测速任务。
func (e *Engine) SpeedStatus() *SpeedJob {
	e.speedMu.Lock()
	defer e.speedMu.Unlock()
	if e.speedJob == nil {
		return nil
	}
	cp := *e.speedJob
	cp.Results = append([]SpeedJobResult(nil), e.speedJob.Results...)
	sort.Slice(cp.Results, func(i, j int) bool { return cp.Results[i].Res.KBps > cp.Results[j].Res.KBps })
	return &cp
}

// StartSpeedTest 对给定代理启动后台测速。
func (e *Engine) StartSpeedTest(ctx context.Context, items []store.Item) (*SpeedJob, error) {
	e.speedMu.Lock()
	if e.speedJob != nil && e.speedJob.Running {
		e.speedMu.Unlock()
		return nil, fmt.Errorf("已有测速任务在运行（%d/%d）", e.speedJob.Done, e.speedJob.Total)
	}
	job := &SpeedJob{ID: time.Now().UnixNano(), Running: true, Total: len(items), StartedAt: time.Now().Unix()}
	e.speedJob = job
	e.speedMu.Unlock()

	set := e.cfg.Get()
	go func() {
		sem := make(chan struct{}, set.SpeedtestConcurrent)
		var wg sync.WaitGroup
		for _, it := range items {
			wg.Add(1)
			sem <- struct{}{}
			go func(it store.Item) {
				defer wg.Done()
				defer func() { <-sem }()
				r := checker.SpeedTest(ctx, it.Proxy(), set.SpeedtestURL, int64(set.SpeedtestMaxMB)<<20,
					time.Duration(set.CheckTimeoutSec)*time.Second, time.Duration(set.SpeedtestSeconds)*time.Second)
				if r.Err == "" || r.Bytes > 0 {
					_ = e.st.SetSpeed(it.ID, r.KBps)
				} else {
					_ = e.st.SetSpeed(it.ID, 0)
				}
				e.speedMu.Lock()
				job.Done++
				job.Results = append(job.Results, SpeedJobResult{ID: it.ID, URL: it.URL, Res: r})
				e.speedMu.Unlock()
			}(it)
		}
		wg.Wait()
		e.speedMu.Lock()
		job.Running = false
		job.EndedAt = time.Now().Unix()
		e.speedMu.Unlock()
	}()
	return e.SpeedStatus(), nil
}

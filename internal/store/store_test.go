package store

import (
	"net/url"
	"testing"
	"time"

	"github.com/Sakuralaaa/proxy-pool-panel/internal/proxy"
)

func openTest(t *testing.T) *Store {
	t.Helper()
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func TestSourcesAndUpsert(t *testing.T) {
	st := openTest(t)
	if err := st.SeedSources(); err != nil {
		t.Fatal(err)
	}
	srcs, _ := st.ListSources()
	if len(srcs) != len(DefaultSources) {
		t.Fatalf("seeded %d want %d", len(srcs), len(DefaultSources))
	}
	a, b := srcs[0].ID, srcs[1].ID
	list := []proxy.Proxy{{Protocol: "socks5", Host: "1.1.1.1", Port: 1080}, {Protocol: "socks5", Host: "2.2.2.2", Port: 1080}}
	n, err := st.UpsertProxies(a, list, time.Hour)
	if err != nil || n != 2 {
		t.Fatalf("new=%d err=%v", n, err)
	}
	// 同一代理被另一个源列出：不新增，但记录来源
	n, err = st.UpsertProxies(b, list[:1], time.Hour)
	if err != nil || n != 0 {
		t.Fatalf("second upsert new=%d err=%v", n, err)
	}
	items, total, err := st.QueryProxies(Filter{Sort: "host"}, true)
	if err != nil || total != 2 {
		t.Fatalf("total=%d err=%v", total, err)
	}
	if len(items[0].Sources) != 2 {
		t.Fatalf("1.1.1.1 should have 2 sources, got %v", items[0].Sources)
	}
	// 按来源过滤
	items, _, _ = st.QueryProxies(Filter{SourceIDs: []int64{b}}, true)
	if len(items) != 1 || items[0].Host != "1.1.1.1" {
		t.Fatalf("source filter: %+v", items)
	}
}

func TestLeaseAndApply(t *testing.T) {
	st := openTest(t)
	_ = st.SeedSources()
	srcs, _ := st.ListSources()
	list := []proxy.Proxy{{Protocol: "socks5", Host: "1.1.1.1", Port: 1080}, {Protocol: "socks5", Host: "2.2.2.2", Port: 1080}}
	if _, err := st.UpsertProxies(srcs[0].ID, list, time.Hour); err != nil {
		t.Fatal(err)
	}
	rows, err := st.LeaseDue(10, time.Minute)
	if err != nil || len(rows) != 2 {
		t.Fatalf("lease rows=%d err=%v", len(rows), err)
	}
	// 租约期间不再重复调度
	again, _ := st.LeaseDue(10, time.Minute)
	if len(again) != 0 {
		t.Fatalf("leased rows should not be returned again: %d", len(again))
	}
	now := time.Now().Unix()
	err = st.ApplyChecks([]CheckUpdate{
		{ID: rows[0].ID, Now: now, NextCheckAt: now + 600, OK: true, LatencyMs: 420, ExitIP: "9.9.9.9", Country: "US", History: "1", SuccessRate: 1},
		{ID: rows[1].ID, Now: now, NextCheckAt: now + 600, OK: false, History: "0", ConsecFail: 5, Err: "x", Archive: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	q := url.Values{"country": {"us"}, "max_latency": {"500"}, "min_success": {"0.5"}}
	items, total, err := st.QueryProxies(ParseFilter(q, true), true)
	if err != nil || total != 1 || items[0].ExitIP != "9.9.9.9" {
		t.Fatalf("filter result total=%d err=%v %+v", total, err, items)
	}
	// 归档的默认不显示
	all, _, _ := st.QueryProxies(Filter{}, true)
	if len(all) != 1 {
		t.Fatalf("archived proxy should be hidden: %d", len(all))
	}
	arch, _, _ := st.QueryProxies(Filter{Archived: "only"}, true)
	if len(arch) != 1 {
		t.Fatalf("archived only: %d", len(arch))
	}
	stats, err := st.GetStats()
	if err != nil || stats.Alive != 1 || stats.Archived != 1 {
		t.Fatalf("stats %+v err=%v", stats, err)
	}
}

func TestAPIKeys(t *testing.T) {
	st := openTest(t)
	k, plain, err := st.CreateKey("test")
	if err != nil {
		t.Fatal(err)
	}
	if id, ok := st.LookupKey(plain); !ok || id != k.ID {
		t.Fatal("lookup failed")
	}
	_ = st.RevokeKey(k.ID)
	if _, ok := st.LookupKey(plain); ok {
		t.Fatal("revoked key should fail")
	}
	if err := st.EnsureKey("env", "fixed-key-123"); err != nil {
		t.Fatal(err)
	}
	if _, ok := st.LookupKey("fixed-key-123"); !ok {
		t.Fatal("ensured key should work")
	}
}

func TestParseFilter(t *testing.T) {
	q := url.Values{"protocol": {"socks5h,http"}, "country": {"us,jp,!cn"}, "min_success": {"60"}, "checked_within": {"30m"}, "alive": {"0"}}
	f := ParseFilter(q, true)
	if len(f.Protocols) != 2 || f.Protocols[0] != "socks5" {
		t.Fatalf("protocols %v", f.Protocols)
	}
	if len(f.Countries) != 2 || f.Countries[1] != "JP" || len(f.ExcludeCC) != 1 {
		t.Fatalf("countries %v %v", f.Countries, f.ExcludeCC)
	}
	if f.MinSuccess != 0.6 || f.CheckedWithin != 30*time.Minute || f.AliveOnly {
		t.Fatalf("filter %+v", f)
	}
}

func TestIPTypeFilterAndStats(t *testing.T) {
	st := openTest(t)
	_ = st.SeedSources()
	srcs, _ := st.ListSources()
	list := []proxy.Proxy{
		{Protocol: "socks5", Host: "10.0.0.1", Port: 1}, {Protocol: "socks5", Host: "10.0.0.2", Port: 1},
		{Protocol: "socks5", Host: "10.0.0.3", Port: 1}, {Protocol: "socks5", Host: "10.0.0.4", Port: 1},
	}
	if _, err := st.UpsertProxies(srcs[0].ID, list, time.Hour); err != nil {
		t.Fatal(err)
	}
	rows, _ := st.LeaseDue(10, time.Minute)
	now := time.Now().Unix()
	byHost := map[string]int64{}
	for _, r := range rows {
		byHost[r.Proxy.Host] = r.ID
	}
	ok := func(host, typ string, native int) CheckUpdate {
		return CheckUpdate{ID: byHost[host], Now: now, NextCheckAt: now + 600, OK: true, LatencyMs: 100, History: "1", SuccessRate: 1,
			IPType: typ, IPTypeConf: 80, IPTypeSrc: "test", RegCountry: "US", Native: native}
	}
	err := st.ApplyChecks([]CheckUpdate{
		ok("10.0.0.1", "residential", 1),
		ok("10.0.0.2", "datacenter", 0),
		ok("10.0.0.3", "mobile", -1),
		{ID: byHost["10.0.0.4"], Now: now, NextCheckAt: now + 600, OK: true, LatencyMs: 100, History: "1", SuccessRate: 1}, // 未分类
	})
	if err != nil {
		t.Fatal(err)
	}
	count := func(q url.Values) int {
		_, total, err := st.QueryProxies(ParseFilter(q, true), true)
		if err != nil {
			t.Fatal(err)
		}
		return total
	}
	if n := count(url.Values{"ip_type": {"residential,mobile"}}); n != 2 {
		t.Fatalf("res+mobile=%d", n)
	}
	if n := count(url.Values{"ip_type": {"家宽"}}); n != 1 {
		t.Fatalf("家宽=%d", n)
	}
	if n := count(url.Values{"ip_type": {"unknown"}}); n != 1 {
		t.Fatalf("unknown=%d", n)
	}
	if n := count(url.Values{"native": {"1"}}); n != 1 {
		t.Fatalf("native=%d", n)
	}
	if n := count(url.Values{"native": {"0"}}); n != 1 {
		t.Fatalf("broadcast=%d", n)
	}
	if n := count(url.Values{"native": {"unknown"}}); n != 2 {
		t.Fatalf("native unknown=%d", n)
	}
	if n := count(url.Values{"ip_type": {"datacenter"}, "native": {"1"}}); n != 0 {
		t.Fatalf("dc+native=%d", n)
	}
	items, _, _ := st.QueryProxies(Filter{Sort: "host"}, true)
	if items[0].IPType != "residential" || items[0].Native == nil || !*items[0].Native || items[0].RegCountry != "US" {
		t.Fatalf("item0 %+v", items[0])
	}
	if items[2].Native != nil || items[3].IPType != "unknown" {
		t.Fatalf("item2/3 %+v %+v", items[2], items[3])
	}
	// 一次不带分类的检测不应覆盖已有分类
	_ = st.ApplyChecks([]CheckUpdate{{ID: byHost["10.0.0.1"], Now: now, NextCheckAt: now + 600, OK: true, LatencyMs: 90, History: "11", SuccessRate: 1}})
	if n := count(url.Values{"ip_type": {"residential"}, "native": {"1"}}); n != 1 {
		t.Fatalf("classification lost: %d", n)
	}
	stats, err := st.GetStats()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int{"residential": 1, "datacenter": 1, "mobile": 1, "unknown": 1}
	for _, kv := range stats.ByIPType {
		if kv.Alive != want[kv.Key] {
			t.Fatalf("by_ip_type %+v", stats.ByIPType)
		}
	}
	if len(stats.ByNative) != 3 || stats.ByNative[0].Alive != 1 || stats.ByNative[1].Alive != 1 || stats.ByNative[2].Alive != 2 {
		t.Fatalf("by_native %+v", stats.ByNative)
	}
	// 回填流程
	missing, _ := st.MissingIPType(0, 100)
	if len(missing) != 1 || missing[0].IP != "10.0.0.4" {
		t.Fatalf("missing %+v", missing)
	}
	if err := st.SetIPTypes([]TypeUpdate{{ID: missing[0].ID, IPType: "datacenter", Conf: 90, Src: "asn-list", RegCountry: "DE", Native: 1}}); err != nil {
		t.Fatal(err)
	}
	if n := count(url.Values{"ip_type": {"dc"}}); n != 2 {
		t.Fatalf("dc after backfill=%d", n)
	}
	_ = st.ResetIPTypes()
	if missing, _ = st.MissingIPType(0, 100); len(missing) != 4 {
		t.Fatalf("after reset %d", len(missing))
	}
}

func TestMigrateOldSchema(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	// schema 常量即 v0.1 的表结构，新列由 migrate 补上；再次打开应幂等
	st.Close()
	st2, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	if _, _, err := st2.QueryProxies(Filter{IPTypes: []string{"mobile"}, Native: "1"}, true); err != nil {
		t.Fatal(err)
	}
}

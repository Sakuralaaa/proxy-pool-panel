package web

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Sakuralaaa/proxy-pool-panel/internal/config"
	"github.com/Sakuralaaa/proxy-pool-panel/internal/geo"
	"github.com/Sakuralaaa/proxy-pool-panel/internal/iptype"
	"github.com/Sakuralaaa/proxy-pool-panel/internal/pool"
	"github.com/Sakuralaaa/proxy-pool-panel/internal/proxy"
	"github.com/Sakuralaaa/proxy-pool-panel/internal/store"
)

func setup(t *testing.T) (*httptest.Server, string) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	_ = st.SeedSources()
	cfg, _ := config.NewManager(st)
	eng := pool.New(st, cfg, geo.New(dir, "", ""), iptype.New(dir))
	srv, err := New(st, cfg, eng, config.Boot{}, "pw", "test")
	if err != nil {
		t.Fatal(err)
	}
	srcs, _ := st.ListSources()
	_, _ = st.UpsertProxies(srcs[0].ID, []proxy.Proxy{{Protocol: "socks5", Host: "1.2.3.4", Port: 1080}, {Protocol: "socks5", Host: "5.6.7.8", Port: 1080}}, time.Hour)
	rows, _ := st.LeaseDue(10, time.Minute)
	now := time.Now().Unix()
	var ups []store.CheckUpdate
	for i, r := range rows {
		ups = append(ups, store.CheckUpdate{ID: r.ID, Now: now, NextCheckAt: now + 600, OK: i == 0, LatencyMs: 300, Country: "JP", History: "1", SuccessRate: 1})
	}
	_ = st.ApplyChecks(ups)
	_, key, _ := st.CreateKey("t")
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts, key
}

func get(t *testing.T, u string) (int, string) {
	resp, err := http.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func TestSubResin(t *testing.T) {
	ts, key := setup(t)
	if code, _ := get(t, ts.URL+"/sub/resin"); code != 401 {
		t.Fatalf("no key should be 401, got %d", code)
	}
	code, body := get(t, ts.URL+"/sub/resin?key="+key+"&country=jp")
	if code != 200 || strings.TrimSpace(body) != "socks5://1.2.3.4:1080" {
		t.Fatalf("code=%d body=%q", code, body)
	}
	code, body = get(t, ts.URL+"/sub/resin?key="+key+"&country=us")
	if code != 200 || strings.TrimSpace(body) != "" {
		t.Fatalf("country filter: code=%d body=%q", code, body)
	}
	code, body = get(t, ts.URL+"/api/proxy/random?key="+key)
	if code != 200 || !strings.HasPrefix(body, "socks5://1.2.3.4") {
		t.Fatalf("random: %d %q", code, body)
	}
	code, body = get(t, ts.URL+"/api/proxies?key="+key)
	if code != 200 || !strings.Contains(body, `"count": 1`) {
		t.Fatalf("api: %d %q", code, body)
	}
	code, body = get(t, ts.URL+"/sub/clash?key="+key)
	if code != 200 || !strings.Contains(body, "proxies:") {
		t.Fatalf("clash: %d %q", code, body)
	}
	if code, _ := get(t, ts.URL+"/healthz"); code != 200 {
		t.Fatal("healthz")
	}
}

func TestAdminAuth(t *testing.T) {
	ts, _ := setup(t)
	if code, _ := get(t, ts.URL+"/admin/api/stats"); code != 401 {
		t.Fatalf("stats without session: %d", code)
	}
	resp, err := http.Post(ts.URL+"/admin/api/login", "application/json", strings.NewReader(`{"password":"pw"}`))
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("login failed: %v %v", err, resp.StatusCode)
	}
	var cookie *http.Cookie
	for _, c := range resp.Cookies() {
		if c.Name == cookieName {
			cookie = c
		}
	}
	if cookie == nil {
		t.Fatal("no cookie")
	}
	req, _ := http.NewRequest("GET", ts.URL+"/admin/api/proxies?alive=1", nil)
	req.AddCookie(cookie)
	r2, err := http.DefaultClient.Do(req)
	if err != nil || r2.StatusCode != 200 {
		t.Fatalf("proxies with session: %v %d", err, r2.StatusCode)
	}
	b, _ := io.ReadAll(r2.Body)
	if !strings.Contains(string(b), `"total":1`) {
		t.Fatalf("body %s", b)
	}
	// 修改类请求缺少 CSRF 头
	req, _ = http.NewRequest("POST", ts.URL+"/admin/api/keys", strings.NewReader(`{}`))
	req.AddCookie(cookie)
	r3, _ := http.DefaultClient.Do(req)
	if r3.StatusCode != 403 {
		t.Fatalf("csrf: %d", r3.StatusCode)
	}
}

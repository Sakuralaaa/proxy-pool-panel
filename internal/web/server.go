// Package web 提供管理面板、后台 API 与基于 API 密钥的订阅接口。
package web

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Sakuralaaa/proxy-pool-panel/internal/config"
	"github.com/Sakuralaaa/proxy-pool-panel/internal/export"
	"github.com/Sakuralaaa/proxy-pool-panel/internal/pool"
	"github.com/Sakuralaaa/proxy-pool-panel/internal/proxy"
	"github.com/Sakuralaaa/proxy-pool-panel/internal/store"
)

//go:embed static
var staticFS embed.FS

const cookieName = "ppp_session"

// Server 是 HTTP 服务。
type Server struct {
	st       *store.Store
	cfg      *config.Manager
	eng      *pool.Engine
	boot     config.Boot
	version  string
	password string
	secret   []byte

	failMu   sync.Mutex
	failures map[string][]time.Time

	keyMu    sync.Mutex
	keyCache map[string]keyCacheEntry
	keyUses  map[int64]int64
}

type keyCacheEntry struct {
	id  int64
	ok  bool
	exp time.Time
}

// New 创建服务。password 为管理员密码（明文，来自环境变量或首次生成）。
func New(st *store.Store, cfg *config.Manager, eng *pool.Engine, boot config.Boot, password, version string) (*Server, error) {
	secret := boot.SessionSecret
	if secret == "" {
		s, _ := st.GetSetting("session_secret")
		if s == "" {
			b := make([]byte, 32)
			_, _ = rand.Read(b)
			s = hex.EncodeToString(b)
			if err := st.SetSetting("session_secret", s); err != nil {
				return nil, err
			}
		}
		secret = s
	}
	// 修改管理员密码会让旧会话失效
	h := sha256.Sum256([]byte(secret + "|" + password))
	return &Server{st: st, cfg: cfg, eng: eng, boot: boot, version: version, password: password, secret: h[:],
		failures: map[string][]time.Time{}, keyCache: map[string]keyCacheEntry{}, keyUses: map[int64]int64{}}, nil
}

// Handler 构建路由。
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", s.healthz)

	// 公开订阅/API（需要 API 密钥）
	mux.Handle("GET /sub/resin", s.withKey(s.subResin))
	mux.Handle("GET /sub/clash", s.withKey(s.subClash))
	mux.Handle("GET /sub/{format}", s.withKey(s.subFormat))
	mux.Handle("GET /api/proxies", s.withKey(s.apiProxies))
	mux.Handle("GET /api/proxy/random", s.withKey(s.apiRandom))

	// 后台 API（会话）
	mux.HandleFunc("POST /admin/api/login", s.login)
	mux.HandleFunc("POST /admin/api/logout", s.logout)
	mux.Handle("GET /admin/api/me", s.withSession(s.me))
	mux.Handle("GET /admin/api/stats", s.withSession(s.stats))
	mux.Handle("GET /admin/api/proxies", s.withSession(s.adminProxies))
	mux.Handle("GET /admin/api/export", s.withSession(s.adminExport))
	mux.Handle("POST /admin/api/proxies/recheck", s.withSession(s.recheck))
	mux.Handle("POST /admin/api/proxies/delete", s.withSession(s.deleteProxies))
	mux.Handle("GET /admin/api/sources", s.withSession(s.listSources))
	mux.Handle("POST /admin/api/sources", s.withSession(s.createSource))
	mux.Handle("PUT /admin/api/sources/{id}", s.withSession(s.updateSource))
	mux.Handle("DELETE /admin/api/sources/{id}", s.withSession(s.deleteSource))
	mux.Handle("POST /admin/api/sources/{id}/fetch", s.withSession(s.fetchSource))
	mux.Handle("POST /admin/api/sources/fetch-all", s.withSession(s.fetchAll))
	mux.Handle("POST /admin/api/sources/restore-defaults", s.withSession(s.restoreDefaults))
	mux.Handle("GET /admin/api/settings", s.withSession(s.getSettings))
	mux.Handle("PUT /admin/api/settings", s.withSession(s.putSettings))
	mux.Handle("POST /admin/api/settings/reset", s.withSession(s.resetSettings))
	mux.Handle("GET /admin/api/keys", s.withSession(s.listKeys))
	mux.Handle("POST /admin/api/keys", s.withSession(s.createKey))
	mux.Handle("PUT /admin/api/keys/{id}", s.withSession(s.renameKey))
	mux.Handle("POST /admin/api/keys/{id}/revoke", s.withSession(s.revokeKey))
	mux.Handle("DELETE /admin/api/keys/{id}", s.withSession(s.deleteKey))
	mux.Handle("POST /admin/api/speedtest", s.withSession(s.startSpeed))
	mux.Handle("GET /admin/api/speedtest", s.withSession(s.speedStatus))

	// 静态页面
	sub, _ := fs.Sub(staticFS, "static")
	fileServer := http.FileServer(http.FS(sub))
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" || r.URL.Path == "/index.html" {
			b, _ := fs.ReadFile(sub, "index.html")
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-cache")
			_, _ = w.Write(b)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		fileServer.ServeHTTP(w, r)
	})
	return securityHeaders(mux)
}

func securityHeaders(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		h.ServeHTTP(w, r)
	})
}

// FlushKeyUses 定期把 API 密钥使用次数写回数据库。
func (s *Server) FlushKeyUses(ctx context.Context) {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		s.keyMu.Lock()
		uses := s.keyUses
		s.keyUses = map[int64]int64{}
		s.keyMu.Unlock()
		for id, n := range uses {
			s.st.TouchKey(id, n)
		}
	}
}

// ---------------- helpers ----------------

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]any{"error": msg})
}

func readJSON(r *http.Request, v any) error {
	return json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(v)
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func pathID(r *http.Request) (int64, error) {
	return strconv.ParseInt(r.PathValue("id"), 10, 64)
}

// ---------------- auth ----------------

func (s *Server) sign(exp int64) string {
	m := hmac.New(sha256.New, s.secret)
	fmt.Fprintf(m, "%d", exp)
	return strconv.FormatInt(exp, 10) + "." + hex.EncodeToString(m.Sum(nil))
}

func (s *Server) validSession(r *http.Request) bool {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return false
	}
	expStr, _, ok := strings.Cut(c.Value, ".")
	if !ok {
		return false
	}
	exp, err := strconv.ParseInt(expStr, 10, 64)
	if err != nil || time.Now().Unix() > exp {
		return false
	}
	return hmac.Equal([]byte(c.Value), []byte(s.sign(exp)))
}

func (s *Server) withSession(h http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.validSession(r) {
			writeErr(w, http.StatusUnauthorized, "未登录或会话已过期")
			return
		}
		// 简单的 CSRF 防护：修改类请求要求自定义请求头（跨站表单无法设置）
		if r.Method != http.MethodGet && r.Header.Get("X-Requested-With") != "ppp" {
			writeErr(w, http.StatusForbidden, "缺少 X-Requested-With 请求头")
			return
		}
		h(w, r)
	})
}

func (s *Server) tooManyFailures(ip string) bool {
	s.failMu.Lock()
	defer s.failMu.Unlock()
	cut := time.Now().Add(-15 * time.Minute)
	var keep []time.Time
	for _, t := range s.failures[ip] {
		if t.After(cut) {
			keep = append(keep, t)
		}
	}
	s.failures[ip] = keep
	return len(keep) >= 10
}

func (s *Server) addFailure(ip string) {
	s.failMu.Lock()
	s.failures[ip] = append(s.failures[ip], time.Now())
	s.failMu.Unlock()
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	if s.tooManyFailures(ip) {
		writeErr(w, http.StatusTooManyRequests, "失败次数过多，请 15 分钟后再试")
		return
	}
	var body struct {
		Password string `json:"password"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if subtle.ConstantTimeCompare([]byte(body.Password), []byte(s.password)) != 1 {
		s.addFailure(ip)
		time.Sleep(400 * time.Millisecond)
		writeErr(w, http.StatusUnauthorized, "密码错误")
		return
	}
	exp := time.Now().Add(7 * 24 * time.Hour).Unix()
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: s.sign(exp), Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Secure: r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https"), Expires: time.Unix(exp, 0)})
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true})
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"ok": true, "version": s.version})
}

func (s *Server) apiKeyFrom(r *http.Request) string {
	if k := r.Header.Get("X-API-Key"); k != "" {
		return strings.TrimSpace(k)
	}
	if a := r.Header.Get("Authorization"); strings.HasPrefix(a, "Bearer ") {
		return strings.TrimSpace(a[7:])
	}
	return strings.TrimSpace(r.URL.Query().Get("key"))
}

func (s *Server) checkKey(k string) (int64, bool) {
	if k == "" {
		return 0, false
	}
	s.keyMu.Lock()
	if e, ok := s.keyCache[k]; ok && time.Now().Before(e.exp) {
		if e.ok {
			s.keyUses[e.id]++
		}
		s.keyMu.Unlock()
		return e.id, e.ok
	}
	s.keyMu.Unlock()
	id, ok := s.st.LookupKey(k)
	s.keyMu.Lock()
	if len(s.keyCache) > 1000 {
		s.keyCache = map[string]keyCacheEntry{}
	}
	s.keyCache[k] = keyCacheEntry{id: id, ok: ok, exp: time.Now().Add(15 * time.Second)}
	if ok {
		s.keyUses[id]++
	}
	s.keyMu.Unlock()
	return id, ok
}

func (s *Server) invalidateKeyCache() {
	s.keyMu.Lock()
	s.keyCache = map[string]keyCacheEntry{}
	s.keyMu.Unlock()
}

func (s *Server) withKey(h http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := clientIP(r)
		if s.tooManyFailures("key:" + ip) {
			writeErr(w, http.StatusTooManyRequests, "无效密钥次数过多，请稍后再试")
			return
		}
		if _, ok := s.checkKey(s.apiKeyFrom(r)); !ok {
			s.addFailure("key:" + ip)
			writeErr(w, http.StatusUnauthorized, "API 密钥无效：请通过 ?key= 或 X-API-Key 请求头提供有效密钥")
			return
		}
		h(w, r)
	})
}

// ---------------- public ----------------

func (s *Server) healthz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.st.Ping(ctx); err != nil {
		writeJSON(w, 503, map[string]any{"status": "error", "error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{"status": "ok", "version": s.version})
}

// publicFilter 解析公开接口的过滤条件：默认只返回存活代理，按延迟排序。
func (s *Server) publicFilter(r *http.Request, defaultProto string) store.Filter {
	q := r.URL.Query()
	f := store.ParseFilter(q, true)
	f.Archived = ""
	if len(f.Protocols) == 0 && defaultProto != "" {
		f.Protocols = []string{defaultProto}
	}
	if q.Get("min_success") == "" {
		f.MinSuccess = s.cfg.Get().DefaultMinSuccess
	}
	if f.Limit > 50000 || f.Limit == 0 {
		f.Limit = 50000
	}
	return f
}

func (s *Server) renderList(w http.ResponseWriter, f store.Filter, format export.Format, filename string) {
	items, _, err := s.st.QueryProxies(f, false)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	b, err := export.Render(format, items)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	w.Header().Set("Content-Type", format.ContentType())
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Proxy-Count", strconv.Itoa(len(items)))
	if filename != "" {
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.%s"`, filename, format.Ext()))
	}
	_, _ = w.Write(b)
}

func (s *Server) subResin(w http.ResponseWriter, r *http.Request) {
	s.renderList(w, s.publicFilter(r, proxy.SOCKS5), export.URLs, "")
}

func (s *Server) subClash(w http.ResponseWriter, r *http.Request) {
	s.renderList(w, s.publicFilter(r, ""), export.Clash, "")
}

func (s *Server) subFormat(w http.ResponseWriter, r *http.Request) {
	f, ok := export.ParseFormat(r.PathValue("format"))
	if !ok {
		writeErr(w, 404, "未知格式，可用：resin / clash / txt / json")
		return
	}
	proto := ""
	if f == export.URLs || f == export.TXT {
		proto = proxy.SOCKS5
	}
	s.renderList(w, s.publicFilter(r, proto), f, "")
}

func (s *Server) apiProxies(w http.ResponseWriter, r *http.Request) {
	f := s.publicFilter(r, "")
	format := export.JSON
	if v := r.URL.Query().Get("format"); v != "" {
		if ff, ok := export.ParseFormat(v); ok {
			format = ff
		}
	}
	s.renderList(w, f, format, "")
}

func (s *Server) apiRandom(w http.ResponseWriter, r *http.Request) {
	f := s.publicFilter(r, "")
	f.Random = true
	f.Limit = 1
	items, _, err := s.st.QueryProxies(f, false)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if len(items) == 0 {
		writeErr(w, 404, "没有符合条件的代理")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	switch strings.ToLower(r.URL.Query().Get("format")) {
	case "json":
		writeJSON(w, 200, items[0])
	case "txt", "plain":
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, items[0].Proxy().Plain()+"\n")
	default:
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, items[0].URL+"\n")
	}
}

// ---------------- admin: proxies ----------------

func (s *Server) adminFilter(r *http.Request) store.Filter {
	q := r.URL.Query()
	f := store.ParseFilter(q, false)
	page, _ := strconv.Atoi(q.Get("page"))
	size, _ := strconv.Atoi(q.Get("page_size"))
	if size <= 0 || size > 500 {
		size = 50
	}
	if page < 1 {
		page = 1
	}
	f.Limit, f.Offset = size, (page-1)*size
	return f
}

func (s *Server) stats(w http.ResponseWriter, r *http.Request) {
	st, err := s.st.GetStats()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"stats": st, "runtime": s.eng.Runtime(), "version": s.version})
}

func (s *Server) adminProxies(w http.ResponseWriter, r *http.Request) {
	f := s.adminFilter(r)
	items, total, err := s.st.QueryProxies(f, true)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if items == nil {
		items = []store.Item{}
	}
	writeJSON(w, 200, map[string]any{"total": total, "items": items})
}

func (s *Server) adminExport(w http.ResponseWriter, r *http.Request) {
	f := store.ParseFilter(r.URL.Query(), false)
	f.Limit, f.Offset = 0, 0
	format, ok := export.ParseFormat(r.URL.Query().Get("format"))
	if !ok {
		format = export.TXT
	}
	name := ""
	if r.URL.Query().Get("download") == "1" {
		name = "proxies-" + time.Now().Format("20060102-1504")
	}
	s.renderList(w, f, format, name)
}

type idsBody struct {
	IDs []int64 `json:"ids"`
	All bool    `json:"all"`
}

func (s *Server) recheck(w http.ResponseWriter, r *http.Request) {
	var b idsBody
	if err := readJSON(r, &b); err != nil {
		writeErr(w, 400, "请求格式错误")
		return
	}
	if len(b.IDs) == 0 && !b.All {
		writeErr(w, 400, "未选择代理")
		return
	}
	n, err := s.st.RecheckIDs(b.IDs)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "count": n})
}

func (s *Server) deleteProxies(w http.ResponseWriter, r *http.Request) {
	var b idsBody
	if err := readJSON(r, &b); err != nil || len(b.IDs) == 0 {
		writeErr(w, 400, "未选择代理")
		return
	}
	n, err := s.st.DeleteProxies(b.IDs)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "count": n})
}

// ---------------- admin: sources ----------------

func (s *Server) listSources(w http.ResponseWriter, r *http.Request) {
	list, err := s.st.ListSources()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if list == nil {
		list = []store.Source{}
	}
	writeJSON(w, 200, map[string]any{"items": list, "fetching": s.eng.Runtime().Fetching})
}

func validateSource(x *store.Source) error {
	x.Name = strings.TrimSpace(x.Name)
	x.URL = strings.TrimSpace(x.URL)
	if !strings.HasPrefix(x.URL, "http://") && !strings.HasPrefix(x.URL, "https://") {
		return errors.New("地址需要以 http:// 或 https:// 开头")
	}
	if x.Name == "" {
		x.Name = x.URL
		if len(x.Name) > 40 {
			x.Name = x.Name[:40]
		}
	}
	x.Protocol = proxy.NormalizeScheme(x.Protocol)
	if x.Protocol == "" {
		x.Protocol = proxy.SOCKS5
	}
	return nil
}

func (s *Server) createSource(w http.ResponseWriter, r *http.Request) {
	var x store.Source
	if err := readJSON(r, &x); err != nil {
		writeErr(w, 400, "请求格式错误")
		return
	}
	if err := validateSource(&x); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	id, err := s.st.CreateSource(x)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if x.Enabled {
		s.eng.TriggerFetch([]int64{id})
	}
	writeJSON(w, 200, map[string]any{"ok": true, "id": id})
}

func (s *Server) updateSource(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeErr(w, 400, "id 无效")
		return
	}
	old, err := s.st.GetSource(id)
	if err != nil {
		writeErr(w, 404, "源不存在")
		return
	}
	// 允许部分更新：先用旧值填充
	raw := map[string]json.RawMessage{}
	if err := readJSON(r, &raw); err != nil {
		writeErr(w, 400, "请求格式错误")
		return
	}
	x := old
	set := func(k string, dst any) {
		if v, ok := raw[k]; ok {
			_ = json.Unmarshal(v, dst)
		}
	}
	set("name", &x.Name)
	set("url", &x.URL)
	set("protocol", &x.Protocol)
	set("enabled", &x.Enabled)
	set("upstream_checked", &x.UpstreamChecked)
	set("note", &x.Note)
	if err := validateSource(&x); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if err := s.st.UpdateSource(x); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) deleteSource(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeErr(w, 400, "id 无效")
		return
	}
	if err := s.st.DeleteSource(id); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) fetchSource(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeErr(w, 400, "id 无效")
		return
	}
	src, err := s.st.GetSource(id)
	if err != nil {
		writeErr(w, 404, "源不存在")
		return
	}
	n, nn, err := s.eng.FetchSource(r.Context(), src)
	if err != nil {
		writeJSON(w, 200, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "count": n, "new": nn})
}

func (s *Server) fetchAll(w http.ResponseWriter, r *http.Request) {
	s.eng.TriggerFetch(nil)
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) restoreDefaults(w http.ResponseWriter, r *http.Request) {
	n, err := s.st.RestoreDefaultSources()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "added": n})
}

// ---------------- admin: settings ----------------

func (s *Server) settingsPayload() map[string]any {
	return map[string]any{"settings": s.cfg.Get(), "defaults": config.Defaults(), "runtime": s.eng.Runtime(), "version": s.version,
		"env": map[string]any{"listen_addr": s.boot.ListenAddr, "data_dir": s.boot.DataDir, "api_key_env": s.boot.APIKey != ""}}
}

func (s *Server) getSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, s.settingsPayload())
}

func (s *Server) putSettings(w http.ResponseWriter, r *http.Request) {
	cur := s.cfg.Get()
	if err := readJSON(r, &cur); err != nil {
		writeErr(w, 400, "请求格式错误")
		return
	}
	if _, err := s.cfg.Update(cur); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, s.settingsPayload())
}

func (s *Server) resetSettings(w http.ResponseWriter, r *http.Request) {
	if _, err := s.cfg.Reset(); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, s.settingsPayload())
}

// ---------------- admin: keys ----------------

func (s *Server) listKeys(w http.ResponseWriter, r *http.Request) {
	list, err := s.st.ListKeys()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if list == nil {
		list = []store.APIKey{}
	}
	writeJSON(w, 200, map[string]any{"items": list})
}

func (s *Server) createKey(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Label string `json:"label"`
	}
	_ = readJSON(r, &b)
	b.Label = strings.TrimSpace(b.Label)
	if b.Label == "" {
		b.Label = "未命名密钥"
	}
	k, plain, err := s.st.CreateKey(b.Label)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "key": plain, "item": k})
}

func (s *Server) renameKey(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeErr(w, 400, "id 无效")
		return
	}
	var b struct {
		Label string `json:"label"`
	}
	if err := readJSON(r, &b); err != nil || strings.TrimSpace(b.Label) == "" {
		writeErr(w, 400, "备注不能为空")
		return
	}
	if err := s.st.RenameKey(id, strings.TrimSpace(b.Label)); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) revokeKey(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeErr(w, 400, "id 无效")
		return
	}
	if err := s.st.RevokeKey(id); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	s.invalidateKeyCache()
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) deleteKey(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeErr(w, 400, "id 无效")
		return
	}
	if err := s.st.DeleteKey(id); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	s.invalidateKeyCache()
	writeJSON(w, 200, map[string]any{"ok": true})
}

// ---------------- admin: speedtest ----------------

func (s *Server) startSpeed(w http.ResponseWriter, r *http.Request) {
	var b struct {
		IDs []int64 `json:"ids"`
		Top int     `json:"top"`
	}
	if err := readJSON(r, &b); err != nil {
		writeErr(w, 400, "请求格式错误")
		return
	}
	var items []store.Item
	var err error
	if len(b.IDs) > 0 {
		if len(b.IDs) > 200 {
			b.IDs = b.IDs[:200]
		}
		items, _, err = s.st.QueryProxies(store.Filter{Archived: "all", IDs: b.IDs}, false)
	} else {
		if b.Top <= 0 {
			b.Top = 10
		}
		if b.Top > 200 {
			b.Top = 200
		}
		items, _, err = s.st.QueryProxies(store.Filter{AliveOnly: true, Limit: b.Top}, false)
	}
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if len(items) == 0 {
		writeErr(w, 400, "没有可测速的代理")
		return
	}
	job, err := s.eng.StartSpeedTest(context.Background(), items)
	if err != nil {
		writeErr(w, 409, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "job": job})
}

func (s *Server) speedStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"job": s.eng.SpeedStatus()})
}

// LogStartup 打印启动信息。
func LogStartup(addr string) {
	slog.Info("面板已启动", "addr", addr)
}

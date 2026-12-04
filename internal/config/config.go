// Package config 管理运行配置：环境变量提供初始默认值，面板中保存的设置（SQLite）优先。
package config

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
)

// Boot 是只能通过环境变量设置的启动参数。
type Boot struct {
	ListenAddr     string
	DataDir        string
	AdminPassword  string
	APIKey         string // 可选：启动时确保存在这个 API 密钥（方便 compose 里给 Resin 用）
	SessionSecret  string
	GeoCountryURL  string
	GeoASNURL      string
	DisableBuiltin bool
}

// LoadBoot 读取启动环境变量。
func LoadBoot() Boot {
	b := Boot{
		ListenAddr:     env("LISTEN_ADDR", ""),
		DataDir:        env("DATA_DIR", "/data"),
		AdminPassword:  os.Getenv("ADMIN_PASSWORD"),
		APIKey:         os.Getenv("API_KEY"),
		SessionSecret:  os.Getenv("SESSION_SECRET"),
		GeoCountryURL:  os.Getenv("GEOIP_COUNTRY_URL"),
		GeoASNURL:      os.Getenv("GEOIP_ASN_URL"),
		DisableBuiltin: envBool("DISABLE_BUILTIN_SOURCES", false),
	}
	if b.ListenAddr == "" {
		b.ListenAddr = ":" + env("PORT", "8080")
	}
	return b
}

// Settings 是可在面板中修改的设置。
type Settings struct {
	FetchIntervalMin    int     `json:"fetch_interval_min"`
	FetchTimeoutSec     int     `json:"fetch_timeout_sec"`
	CheckConcurrency    int     `json:"check_concurrency"`
	CheckTimeoutSec     int     `json:"check_timeout_sec"`
	CheckURL            string  `json:"check_url"`
	RecheckAliveMin     int     `json:"recheck_alive_min"`
	RecheckDeadMin      int     `json:"recheck_dead_min"`
	MaxConsecFail       int     `json:"max_consec_fail"`
	DropMode            string  `json:"drop_mode"` // archive | delete
	HistorySize         int     `json:"history_size"`
	ArchiveRetryHours   int     `json:"archive_retry_hours"`
	ArchiveKeepDays     int     `json:"archive_keep_days"`
	SpeedtestURL        string  `json:"speedtest_url"`
	SpeedtestMaxMB      int     `json:"speedtest_max_mb"`
	SpeedtestSeconds    int     `json:"speedtest_seconds"`
	SpeedtestConcurrent int     `json:"speedtest_concurrency"`
	GeoEnabled          bool    `json:"geo_enabled"`
	DefaultMinSuccess   float64 `json:"default_min_success"`
}

// Defaults 返回内置默认值叠加环境变量。
func Defaults() Settings {
	return Settings{
		FetchIntervalMin:    envInt("FETCH_INTERVAL_MIN", 30),
		FetchTimeoutSec:     envInt("FETCH_TIMEOUT_SEC", 30),
		CheckConcurrency:    envInt("CHECK_CONCURRENCY", 200),
		CheckTimeoutSec:     envInt("CHECK_TIMEOUT_SEC", 10),
		CheckURL:            env("CHECK_URL", "https://www.cloudflare.com/cdn-cgi/trace"),
		RecheckAliveMin:     envInt("RECHECK_ALIVE_MIN", 10),
		RecheckDeadMin:      envInt("RECHECK_DEAD_MIN", 60),
		MaxConsecFail:       envInt("MAX_CONSEC_FAIL", 5),
		DropMode:            env("DROP_MODE", "archive"),
		HistorySize:         envInt("HISTORY_SIZE", 10),
		ArchiveRetryHours:   envInt("ARCHIVE_RETRY_HOURS", 24),
		ArchiveKeepDays:     envInt("ARCHIVE_KEEP_DAYS", 7),
		SpeedtestURL:        env("SPEEDTEST_URL", "https://speed.cloudflare.com/__down?bytes=10000000"),
		SpeedtestMaxMB:      envInt("SPEEDTEST_MAX_MB", 5),
		SpeedtestSeconds:    envInt("SPEEDTEST_SECONDS", 15),
		SpeedtestConcurrent: envInt("SPEEDTEST_CONCURRENCY", 4),
		GeoEnabled:          envBool("GEOIP_ENABLED", true),
		DefaultMinSuccess:   envFloat("DEFAULT_MIN_SUCCESS", 0),
	}
}

// Validate 校验并修正设置。
func (s *Settings) Validate() error {
	clamp := func(v *int, lo, hi int) {
		if *v < lo {
			*v = lo
		}
		if *v > hi {
			*v = hi
		}
	}
	clamp(&s.FetchIntervalMin, 5, 24*60)
	clamp(&s.FetchTimeoutSec, 5, 300)
	clamp(&s.CheckConcurrency, 1, 2000)
	clamp(&s.CheckTimeoutSec, 2, 60)
	clamp(&s.RecheckAliveMin, 1, 24*60)
	clamp(&s.RecheckDeadMin, 1, 7*24*60)
	clamp(&s.MaxConsecFail, 1, 100)
	clamp(&s.HistorySize, 3, 50)
	clamp(&s.ArchiveRetryHours, 1, 24*30)
	clamp(&s.ArchiveKeepDays, 1, 365)
	clamp(&s.SpeedtestMaxMB, 1, 100)
	clamp(&s.SpeedtestSeconds, 3, 120)
	clamp(&s.SpeedtestConcurrent, 1, 32)
	if s.DefaultMinSuccess < 0 || s.DefaultMinSuccess > 1 {
		s.DefaultMinSuccess = 0
	}
	if s.DropMode != "delete" {
		s.DropMode = "archive"
	}
	for name, raw := range map[string]string{"检测地址": s.CheckURL, "测速地址": s.SpeedtestURL} {
		u, err := url.Parse(strings.TrimSpace(raw))
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fmt.Errorf("%s无效：需要 http(s):// 开头的完整地址", name)
		}
	}
	s.CheckURL = strings.TrimSpace(s.CheckURL)
	s.SpeedtestURL = strings.TrimSpace(s.SpeedtestURL)
	return nil
}

// Store 是设置持久化接口。
type Store interface {
	GetSetting(key string) (string, error)
	SetSetting(key, value string) error
}

const settingsKey = "app_settings"

// Manager 持有当前设置。
type Manager struct {
	mu    sync.RWMutex
	cur   Settings
	store Store
}

// NewManager 读取默认值并用数据库中保存的值覆盖。
func NewManager(st Store) (*Manager, error) {
	m := &Manager{cur: Defaults(), store: st}
	if raw, err := st.GetSetting(settingsKey); err == nil && raw != "" {
		s := Defaults()
		if err := json.Unmarshal([]byte(raw), &s); err == nil {
			m.cur = s
		}
	}
	if err := m.cur.Validate(); err != nil {
		d := Defaults()
		m.cur = d
	}
	return m, nil
}

// Get 返回当前设置副本。
func (m *Manager) Get() Settings {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.cur
}

// Update 校验并保存。
func (m *Manager) Update(s Settings) (Settings, error) {
	if err := s.Validate(); err != nil {
		return s, err
	}
	raw, _ := json.Marshal(s)
	if err := m.store.SetSetting(settingsKey, string(raw)); err != nil {
		return s, err
	}
	m.mu.Lock()
	m.cur = s
	m.mu.Unlock()
	return s, nil
}

// Reset 恢复默认（环境变量）设置。
func (m *Manager) Reset() (Settings, error) {
	d := Defaults()
	_ = d.Validate()
	if err := m.store.SetSetting(settingsKey, ""); err != nil {
		return d, err
	}
	m.mu.Lock()
	m.cur = d
	m.mu.Unlock()
	return d, nil
}

func env(k, def string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return def
}

func envInt(k string, def int) int {
	if v, err := strconv.Atoi(strings.TrimSpace(os.Getenv(k))); err == nil {
		return v
	}
	return def
}

func envFloat(k string, def float64) float64 {
	if v, err := strconv.ParseFloat(strings.TrimSpace(os.Getenv(k)), 64); err == nil {
		return v
	}
	return def
}

func envBool(k string, def bool) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(k))) {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	}
	return def
}

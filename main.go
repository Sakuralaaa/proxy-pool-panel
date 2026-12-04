// proxy-pool-panel：公开代理收集、检测、筛选与订阅面板。
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/Sakuralaaa/proxy-pool-panel/internal/config"
	"github.com/Sakuralaaa/proxy-pool-panel/internal/geo"
	"github.com/Sakuralaaa/proxy-pool-panel/internal/iptype"
	"github.com/Sakuralaaa/proxy-pool-panel/internal/pool"
	"github.com/Sakuralaaa/proxy-pool-panel/internal/store"
	"github.com/Sakuralaaa/proxy-pool-panel/internal/web"
)

var version = "dev"

func main() {
	healthcheck := flag.Bool("healthcheck", false, "检查本机 /healthz 后退出（供 Docker HEALTHCHECK 使用）")
	showVersion := flag.Bool("version", false, "打印版本")
	flag.Parse()
	if *showVersion {
		fmt.Println(version)
		return
	}
	boot := config.LoadBoot()
	if *healthcheck {
		os.Exit(runHealthcheck(boot.ListenAddr))
	}

	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})))
	slog.Info("proxy-pool-panel 启动", "version", version, "data", boot.DataDir)

	st, err := store.Open(boot.DataDir)
	if err != nil {
		slog.Error("打开数据库失败", "err", err)
		os.Exit(1)
	}
	defer st.Close()
	if !boot.DisableBuiltin {
		if err := st.SeedSources(); err != nil {
			slog.Error("写入内置订阅源失败", "err", err)
		}
	}
	cfg, err := config.NewManager(st)
	if err != nil {
		slog.Error("读取设置失败", "err", err)
		os.Exit(1)
	}

	password := boot.AdminPassword
	if password == "" {
		password, _ = st.GetSetting("generated_admin_password")
		if password == "" {
			b := make([]byte, 9)
			_, _ = rand.Read(b)
			password = hex.EncodeToString(b)
			_ = st.SetSetting("generated_admin_password", password)
		}
		slog.Warn("未设置 ADMIN_PASSWORD，使用自动生成的管理员密码（建议通过环境变量设置）", "password", password)
	}
	if boot.APIKey != "" {
		if err := st.EnsureKey("环境变量 API_KEY", boot.APIKey); err != nil {
			slog.Error("写入 API_KEY 失败", "err", err)
		}
	}

	g := geo.New(filepath.Join(boot.DataDir, "geoip"), boot.GeoCountryURL, boot.GeoASNURL)
	ipt := iptype.New(filepath.Join(boot.DataDir, "iptype"))
	eng := pool.New(st, cfg, g, ipt)
	srv, err := web.New(st, cfg, eng, boot, password, version)
	if err != nil {
		slog.Error("初始化 Web 服务失败", "err", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	go eng.Run(ctx)
	go srv.FlushKeyUses(ctx)

	hs := &http.Server{Addr: boot.ListenAddr, Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		web.LogStartup(boot.ListenAddr)
		if err := hs.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("HTTP 服务异常退出", "err", err)
			stop()
		}
	}()
	<-ctx.Done()
	slog.Info("正在退出…")
	sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = hs.Shutdown(sctx)
	time.Sleep(1200 * time.Millisecond) // 等待检测结果写回
}

func runHealthcheck(addr string) int {
	host := addr
	if len(host) > 0 && host[0] == ':' {
		host = "127.0.0.1" + host
	}
	c := http.Client{Timeout: 3 * time.Second}
	resp, err := c.Get("http://" + host + "/healthz")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		return 1
	}
	return 0
}

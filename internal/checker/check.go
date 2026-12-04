package checker

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Sakuralaaa/proxy-pool-panel/internal/proxy"
)

// Result 是一次检测的结果。
type Result struct {
	OK        bool
	LatencyMs int
	ExitIP    string
	Stage     string // handshake / https / ok
	Err       string
}

var ipRe = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b|\b[0-9a-fA-F]{1,4}(?::[0-9a-fA-F]{0,4}){2,7}\b`)

func newClient(p proxy.Proxy, timeout time.Duration, handshakeOK *atomic.Bool) (*http.Client, *http.Transport) {
	tr := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			c, err := Dial(ctx, p, addr, timeout)
			if err == nil && handshakeOK != nil {
				handshakeOK.Store(true)
			}
			return c, err
		},
		TLSHandshakeTimeout:   timeout,
		ResponseHeaderTimeout: timeout,
		DisableKeepAlives:     true,
		ForceAttemptHTTP2:     false,
		MaxIdleConns:          0,
	}
	cl := &http.Client{
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}
	return cl, tr
}

// Check 执行两步检测：1) 代理握手（SOCKS5 支持无认证/用户名密码）；2) 通过代理发起真实 HTTPS 请求。
func Check(ctx context.Context, p proxy.Proxy, checkURL string, timeout time.Duration) Result {
	ctx, cancel := context.WithTimeout(ctx, timeout*2)
	defer cancel()
	var hs atomic.Bool
	cl, tr := newClient(p, timeout, &hs)
	defer tr.CloseIdleConnections()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, checkURL, nil)
	if err != nil {
		return Result{Stage: "config", Err: "检测地址无效: " + err.Error()}
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; proxy-pool-panel/1.0)")
	req.Header.Set("Accept", "*/*")
	start := time.Now()
	resp, err := cl.Do(req)
	if err != nil {
		var he *HandshakeError
		if errors.As(err, &he) || !hs.Load() {
			msg := err.Error()
			if he != nil {
				msg = he.Error()
			}
			return Result{Stage: "handshake", Err: shortErr(msg)}
		}
		return Result{Stage: "https", Err: shortErr("HTTPS 请求失败: " + err.Error())}
	}
	latency := int(time.Since(start).Milliseconds())
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if resp.StatusCode >= 400 {
		return Result{Stage: "https", LatencyMs: latency, Err: fmt.Sprintf("HTTPS 返回状态码 %d", resp.StatusCode)}
	}
	if latency < 1 {
		latency = 1
	}
	return Result{OK: true, Stage: "ok", LatencyMs: latency, ExitIP: ExtractIP(string(body))}
}

// ExtractIP 从检测响应里提取出口 IP：支持 cloudflare trace 的 ip= 行、ipify 纯文本、JSON 等。
func ExtractIP(body string) string {
	for _, line := range strings.Split(body, "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "ip="); ok {
			if ip := net.ParseIP(strings.TrimSpace(v)); ip != nil {
				return ip.String()
			}
		}
	}
	for _, m := range ipRe.FindAllString(body, 5) {
		if ip := net.ParseIP(m); ip != nil {
			return ip.String()
		}
	}
	return ""
}

func shortErr(s string) string {
	s = strings.ReplaceAll(s, "\n", " ")
	if len(s) > 240 {
		s = s[:240] + "…"
	}
	return s
}

// SpeedResult 是一次测速结果。
type SpeedResult struct {
	KBps  float64 `json:"kbps"`
	Bytes int64   `json:"bytes"`
	Ms    int64   `json:"ms"`
	Err   string  `json:"error,omitempty"`
}

// SpeedTest 通过代理下载 speedURL，最多 maxBytes 字节或 maxDur 时间，返回平均吞吐 KB/s。
func SpeedTest(ctx context.Context, p proxy.Proxy, speedURL string, maxBytes int64, timeout, maxDur time.Duration) SpeedResult {
	ctx, cancel := context.WithTimeout(ctx, timeout+maxDur)
	defer cancel()
	cl, tr := newClient(p, timeout, nil)
	defer tr.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, speedURL, nil)
	if err != nil {
		return SpeedResult{Err: err.Error()}
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; proxy-pool-panel/1.0)")
	resp, err := cl.Do(req)
	if err != nil {
		return SpeedResult{Err: shortErr(err.Error())}
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return SpeedResult{Err: fmt.Sprintf("状态码 %d", resp.StatusCode)}
	}
	start := time.Now()
	stop := time.AfterFunc(maxDur, cancel)
	defer stop.Stop()
	n, err := io.Copy(io.Discard, io.LimitReader(resp.Body, maxBytes))
	el := time.Since(start)
	if el <= 0 {
		el = time.Millisecond
	}
	res := SpeedResult{Bytes: n, Ms: el.Milliseconds(), KBps: float64(n) / 1024 / el.Seconds()}
	if n == 0 && err != nil {
		res.Err = shortErr(err.Error())
	}
	return res
}

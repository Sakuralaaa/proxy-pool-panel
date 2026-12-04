// Package export 把代理列表输出为 txt / URL 行 / JSON / Clash YAML。
package export

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/Sakuralaaa/proxy-pool-panel/internal/store"
)

// Format 输出格式。
type Format string

const (
	TXT   Format = "txt"  // host:port（带认证时 user:pass@host:port）
	URLs  Format = "urls" // socks5://host:port
	JSON  Format = "json"
	Clash Format = "clash"
)

// ParseFormat 解析格式名。
func ParseFormat(s string) (Format, bool) {
	switch strings.ToLower(s) {
	case "txt", "text", "plain":
		return TXT, true
	case "urls", "url", "socks5", "lines", "resin":
		return URLs, true
	case "json":
		return JSON, true
	case "clash", "yaml", "yml":
		return Clash, true
	}
	return "", false
}

// ContentType 返回 MIME 类型。
func (f Format) ContentType() string {
	switch f {
	case JSON:
		return "application/json; charset=utf-8"
	case Clash:
		return "text/yaml; charset=utf-8"
	}
	return "text/plain; charset=utf-8"
}

// Ext 返回文件扩展名。
func (f Format) Ext() string {
	switch f {
	case JSON:
		return "json"
	case Clash:
		return "yaml"
	}
	return "txt"
}

// Render 渲染。
func Render(f Format, items []store.Item) ([]byte, error) {
	switch f {
	case TXT:
		var b strings.Builder
		for _, it := range items {
			b.WriteString(it.Proxy().Plain())
			b.WriteByte('\n')
		}
		return []byte(b.String()), nil
	case URLs:
		var b strings.Builder
		for _, it := range items {
			b.WriteString(it.URL)
			b.WriteByte('\n')
		}
		return []byte(b.String()), nil
	case JSON:
		return json.MarshalIndent(map[string]any{"count": len(items), "items": items}, "", "  ")
	case Clash:
		return []byte(ClashYAML(items)), nil
	}
	return nil, fmt.Errorf("未知格式 %s", f)
}

func yq(s string) string { return strconv.Quote(s) }

// ClashYAML 生成 Clash / Mihomo 配置片段（含一个 url-test 分组）。SOCKS4 不受 Clash 支持，会被跳过。
func ClashYAML(items []store.Item) string {
	var b strings.Builder
	b.WriteString("# 由 proxy-pool-panel 生成\nproxies:\n")
	var names []string
	used := map[string]bool{}
	for _, it := range items {
		typ := ""
		switch it.Protocol {
		case "socks5":
			typ = "socks5"
		case "http":
			typ = "http"
		default:
			continue
		}
		cc := it.Country
		if cc == "" {
			cc = "XX"
		}
		name := fmt.Sprintf("%s %s:%d", cc, it.Host, it.Port)
		if used[name] {
			name = fmt.Sprintf("%s #%d", name, it.ID)
		}
		used[name] = true
		names = append(names, name)
		fmt.Fprintf(&b, "  - name: %s\n    type: %s\n    server: %s\n    port: %d\n", yq(name), typ, yq(it.Host), it.Port)
		if it.Username != "" {
			fmt.Fprintf(&b, "    username: %s\n    password: %s\n", yq(it.Username), yq(it.Password))
		}
		if typ == "socks5" {
			b.WriteString("    udp: false\n")
		}
	}
	if len(names) == 0 {
		b.WriteString("  []\n")
		return b.String()
	}
	b.WriteString("proxy-groups:\n  - name: \"proxy-pool\"\n    type: url-test\n    url: \"https://www.gstatic.com/generate_204\"\n    interval: 300\n    tolerance: 100\n    proxies:\n")
	for _, n := range names {
		fmt.Fprintf(&b, "      - %s\n", yq(n))
	}
	b.WriteString("rules:\n  - MATCH,proxy-pool\n")
	return b.String()
}

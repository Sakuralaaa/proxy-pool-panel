// Package proxy 定义代理结构并负责把各种格式的代理行解析成统一结构。
package proxy

import (
	"bufio"
	"io"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// 支持的协议
const (
	SOCKS5 = "socks5"
	SOCKS4 = "socks4"
	HTTP   = "http"
)

// Proxy 是一个标准化后的代理。
type Proxy struct {
	Protocol string `json:"protocol"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	User     string `json:"username,omitempty"`
	Pass     string `json:"password,omitempty"`
}

// Addr 返回 host:port。
func (p Proxy) Addr() string { return net.JoinHostPort(p.Host, strconv.Itoa(p.Port)) }

// URL 返回 scheme://[user:pass@]host:port 形式。
func (p Proxy) URL() string {
	var b strings.Builder
	b.WriteString(p.Protocol)
	b.WriteString("://")
	if p.User != "" {
		b.WriteString(url.UserPassword(p.User, p.Pass).String())
		b.WriteString("@")
	}
	b.WriteString(p.Addr())
	return b.String()
}

// Plain 返回不带协议前缀的 [user:pass@]host:port。
func (p Proxy) Plain() string {
	if p.User != "" {
		return url.UserPassword(p.User, p.Pass).String() + "@" + p.Addr()
	}
	return p.Addr()
}

// Key 是去重用的唯一键。
func (p Proxy) Key() string { return p.URL() }

var (
	schemeRe   = regexp.MustCompile(`(?i)^([a-z0-9]+)://`)
	domainRe   = regexp.MustCompile(`^(?i)[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$`)
	fallbackRe = regexp.MustCompile(`((?:\d{1,3}\.){3}\d{1,3}):(\d{1,5})`)
)

// NormalizeScheme 把各种写法映射到 socks5 / socks4 / http，未知返回空串。
func NormalizeScheme(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "socks5", "socks5h", "socks":
		return SOCKS5
	case "socks4", "socks4a":
		return SOCKS4
	case "http", "https":
		return HTTP
	}
	return ""
}

// ParseLine 解析单行。defaultProto 用于没有协议前缀的行。
// 支持：
//
//	host:port
//	scheme://host:port
//	scheme://user:pass@host:port
//	user:pass@host:port
//	host:port:user:pass
//	以及行内夹杂其它文字时的 IP:PORT 兜底提取
func ParseLine(line, defaultProto string) (Proxy, bool) {
	line = strings.TrimSpace(strings.TrimPrefix(line, "\ufeff"))
	if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//") {
		return Proxy{}, false
	}
	proto := NormalizeScheme(defaultProto)
	if proto == "" {
		proto = SOCKS5
	}
	rest := line
	if m := schemeRe.FindStringSubmatch(line); m != nil {
		ps := NormalizeScheme(m[1])
		if ps == "" {
			return Proxy{}, false
		}
		proto = ps
		rest = line[len(m[0]):]
	}
	// 只取第一段（去掉注释、国家等附加字段）
	if i := strings.IndexAny(rest, " \t,;|"); i >= 0 {
		rest = rest[:i]
	}
	rest = strings.TrimRight(rest, "/")
	if p, ok := parseHostPart(rest, proto); ok {
		return p, true
	}
	// 兜底：从整行里提取第一个 IPv4:PORT
	if m := fallbackRe.FindStringSubmatch(line); m != nil {
		port, _ := strconv.Atoi(m[2])
		p := Proxy{Protocol: proto, Host: m[1], Port: port}
		if validHost(p.Host) && port > 0 && port < 65536 {
			return p, true
		}
	}
	return Proxy{}, false
}

func parseHostPart(s, proto string) (Proxy, bool) {
	p := Proxy{Protocol: proto}
	hostport := s
	if at := strings.LastIndex(s, "@"); at >= 0 {
		ui := s[:at]
		hostport = s[at+1:]
		user, pass, _ := strings.Cut(ui, ":")
		if u, err := url.PathUnescape(user); err == nil {
			user = u
		}
		if pw, err := url.PathUnescape(pass); err == nil {
			pass = pw
		}
		p.User, p.Pass = user, pass
	} else if !strings.HasPrefix(s, "[") && strings.Count(s, ":") == 3 {
		// host:port:user:pass
		parts := strings.SplitN(s, ":", 4)
		hostport = parts[0] + ":" + parts[1]
		p.User, p.Pass = parts[2], parts[3]
	}
	host, portStr, err := net.SplitHostPort(hostport)
	if err != nil {
		return Proxy{}, false
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port <= 0 || port > 65535 {
		return Proxy{}, false
	}
	host = strings.ToLower(host)
	if !validHost(host) {
		return Proxy{}, false
	}
	p.Host, p.Port = host, port
	return p, true
}

// validHost 只接受公网 IP 或域名，拒绝内网/回环等地址，避免把检测流量打进内网。
func validHost(h string) bool {
	if ip := net.ParseIP(h); ip != nil {
		return IsPublicIP(ip)
	}
	if h == "localhost" || strings.HasSuffix(h, ".local") || strings.HasSuffix(h, ".internal") {
		return false
	}
	return len(h) <= 253 && domainRe.MatchString(h)
}

// IsPublicIP 判断是否为公网地址。
func IsPublicIP(ip net.IP) bool {
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsInterfaceLocalMulticast() {
		return false
	}
	if v4 := ip.To4(); v4 != nil {
		// 0.0.0.0/8, 100.64.0.0/10 (CGNAT), 198.18.0.0/15, 240.0.0.0/4
		if v4[0] == 0 || v4[0] >= 240 || (v4[0] == 100 && v4[1]&0xc0 == 64) || (v4[0] == 198 && (v4[1] == 18 || v4[1] == 19)) {
			return false
		}
	}
	return true
}

// ParseList 解析整段文本，返回去重后的代理列表与被忽略的行数。
func ParseList(r io.Reader, defaultProto string) (out []Proxy, skipped int) {
	seen := make(map[string]struct{})
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Text()
		t := strings.TrimSpace(line)
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		p, ok := ParseLine(t, defaultProto)
		if !ok {
			skipped++
			continue
		}
		k := p.Key()
		if _, dup := seen[k]; dup {
			continue
		}
		seen[k] = struct{}{}
		out = append(out, p)
	}
	return out, skipped
}

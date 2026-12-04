package proxy

import (
	"strings"
	"testing"
)

func TestParseLine(t *testing.T) {
	cases := []struct {
		in, def, want string
		ok            bool
	}{
		{"1.2.3.4:1080", "socks5", "socks5://1.2.3.4:1080", true},
		{"1.2.3.4:8080", "http", "http://1.2.3.4:8080", true},
		{"socks5://1.2.3.4:1080", "http", "socks5://1.2.3.4:1080", true},
		{"socks5h://1.2.3.4:1080", "http", "socks5://1.2.3.4:1080", true},
		{"SOCKS5://u:p@1.2.3.4:1080", "", "socks5://u:p@1.2.3.4:1080", true},
		{"u:p@1.2.3.4:1080", "socks5", "socks5://u:p@1.2.3.4:1080", true},
		{"1.2.3.4:1080:user:pass", "socks5", "socks5://user:pass@1.2.3.4:1080", true},
		{"https://5.6.7.8:3128", "socks5", "http://5.6.7.8:3128", true},
		{"socks4a://5.6.7.8:1080", "socks5", "socks4://5.6.7.8:1080", true},
		{"1.2.3.4:1080 US elite", "socks5", "socks5://1.2.3.4:1080", true},
		{"proxy.example.com:1080", "socks5", "socks5://proxy.example.com:1080", true},
		{"foo 8.8.4.4:3128 bar", "http", "http://8.8.4.4:3128", true},
		{"127.0.0.1:1080", "socks5", "", false},
		{"192.168.1.1:1080", "socks5", "", false},
		{"10.0.0.1:1080", "socks5", "", false},
		{"1.2.3.4:0", "socks5", "", false},
		{"1.2.3.4:70000", "socks5", "", false},
		{"# comment", "socks5", "", false},
		{"ftp://1.2.3.4:21", "socks5", "", false},
		{"", "socks5", "", false},
	}
	for _, c := range cases {
		p, ok := ParseLine(c.in, c.def)
		if ok != c.ok {
			t.Errorf("%q: ok=%v want %v", c.in, ok, c.ok)
			continue
		}
		if ok && p.URL() != c.want {
			t.Errorf("%q: got %s want %s", c.in, p.URL(), c.want)
		}
	}
}

func TestParseListDedupe(t *testing.T) {
	in := "1.2.3.4:1080\nsocks5://1.2.3.4:1080\nsocks5h://1.2.3.4:1080\n\n# x\ngarbage\n5.6.7.8:1080\n"
	out, skipped := ParseList(strings.NewReader(in), "socks5")
	if len(out) != 2 {
		t.Fatalf("want 2 got %d: %v", len(out), out)
	}
	if skipped != 1 {
		t.Fatalf("want 1 skipped got %d", skipped)
	}
}

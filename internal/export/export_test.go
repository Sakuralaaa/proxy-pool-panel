package export

import (
	"strings"
	"testing"

	"github.com/Sakuralaaa/proxy-pool-panel/internal/store"
)

func items() []store.Item {
	a := store.Item{ID: 1, Protocol: "socks5", Host: "1.2.3.4", Port: 1080, Country: "US"}
	a.URL = a.Proxy().URL()
	b := store.Item{ID: 2, Protocol: "socks5", Host: "5.6.7.8", Port: 1081, Username: "u", Password: "p"}
	b.URL = b.Proxy().URL()
	c := store.Item{ID: 3, Protocol: "socks4", Host: "9.9.9.9", Port: 4145}
	c.URL = c.Proxy().URL()
	return []store.Item{a, b, c}
}

func TestRenderURLs(t *testing.T) {
	out, _ := Render(URLs, items())
	want := "socks5://1.2.3.4:1080\nsocks5://u:p@5.6.7.8:1081\nsocks4://9.9.9.9:4145\n"
	if string(out) != want {
		t.Fatalf("got %q", out)
	}
	txt, _ := Render(TXT, items()[:2])
	if string(txt) != "1.2.3.4:1080\nu:p@5.6.7.8:1081\n" {
		t.Fatalf("txt %q", txt)
	}
}

func TestClash(t *testing.T) {
	y := ClashYAML(items())
	if !strings.Contains(y, "type: socks5") || !strings.Contains(y, `username: "u"`) {
		t.Fatal(y)
	}
	if strings.Contains(y, "9.9.9.9") {
		t.Fatal("socks4 should be skipped in clash output")
	}
	if !strings.Contains(y, "MATCH,proxy-pool") {
		t.Fatal("missing rules")
	}
}

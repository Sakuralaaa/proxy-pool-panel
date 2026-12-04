package checker

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/Sakuralaaa/proxy-pool-panel/internal/proxy"
)

// fakeSOCKS5 启动一个最小 SOCKS5 服务；user 非空时要求用户名密码认证。
func fakeSOCKS5(t *testing.T, user, pass string) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go handleSOCKS5(c, user, pass)
		}
	}()
	return ln.Addr().String()
}

func handleSOCKS5(c net.Conn, user, pass string) {
	defer c.Close()
	buf := make([]byte, 512)
	if _, err := io.ReadFull(c, buf[:2]); err != nil {
		return
	}
	methods := make([]byte, buf[1])
	io.ReadFull(c, methods)
	want := byte(0)
	if user != "" {
		want = 2
	}
	found := false
	for _, m := range methods {
		if m == want {
			found = true
		}
	}
	if !found {
		c.Write([]byte{5, 0xff})
		return
	}
	c.Write([]byte{5, want})
	if want == 2 {
		io.ReadFull(c, buf[:2])
		u := make([]byte, buf[1])
		io.ReadFull(c, u)
		io.ReadFull(c, buf[:1])
		p := make([]byte, buf[0])
		io.ReadFull(c, p)
		if string(u) != user || string(p) != pass {
			c.Write([]byte{1, 1})
			return
		}
		c.Write([]byte{1, 0})
	}
	io.ReadFull(c, buf[:4])
	var host string
	switch buf[3] {
	case 1:
		io.ReadFull(c, buf[:4])
		host = net.IP(buf[:4]).String()
	case 3:
		io.ReadFull(c, buf[:1])
		n := int(buf[0])
		io.ReadFull(c, buf[:n])
		host = string(buf[:n])
	}
	io.ReadFull(c, buf[:2])
	port := binary.BigEndian.Uint16(buf[:2])
	up, err := net.Dial("tcp", net.JoinHostPort(host, strconv.Itoa(int(port))))
	if err != nil {
		c.Write([]byte{5, 5, 0, 1, 0, 0, 0, 0, 0, 0})
		return
	}
	defer up.Close()
	c.Write([]byte{5, 0, 0, 1, 0, 0, 0, 0, 0, 0})
	go io.Copy(up, c)
	io.Copy(c, up)
}

func target(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "fl=1\nip=203.0.113.9\nts=1\n")
	}))
	t.Cleanup(srv.Close)
	return srv
}

func splitAddr(t *testing.T, addr string) (string, int) {
	h, p, _ := net.SplitHostPort(addr)
	n, _ := strconv.Atoi(p)
	return h, n
}

func TestCheckSOCKS5NoAuth(t *testing.T) {
	srv := target(t)
	h, p := splitAddr(t, fakeSOCKS5(t, "", ""))
	res := Check(context.Background(), proxy.Proxy{Protocol: "socks5", Host: h, Port: p}, srv.URL, 3*time.Second)
	if !res.OK {
		t.Fatalf("expected ok, got %+v", res)
	}
	if res.ExitIP != "203.0.113.9" {
		t.Fatalf("exit ip %q", res.ExitIP)
	}
	if res.LatencyMs <= 0 {
		t.Fatal("latency should be > 0")
	}
}

func TestCheckSOCKS5Auth(t *testing.T) {
	srv := target(t)
	h, p := splitAddr(t, fakeSOCKS5(t, "alice", "s3cret"))
	ok := Check(context.Background(), proxy.Proxy{Protocol: "socks5", Host: h, Port: p, User: "alice", Pass: "s3cret"}, srv.URL, 3*time.Second)
	if !ok.OK {
		t.Fatalf("auth should pass: %+v", ok)
	}
	bad := Check(context.Background(), proxy.Proxy{Protocol: "socks5", Host: h, Port: p, User: "alice", Pass: "wrong"}, srv.URL, 3*time.Second)
	if bad.OK || bad.Stage != "handshake" {
		t.Fatalf("wrong password should fail in handshake: %+v", bad)
	}
	none := Check(context.Background(), proxy.Proxy{Protocol: "socks5", Host: h, Port: p}, srv.URL, 3*time.Second)
	if none.OK || none.Stage != "handshake" {
		t.Fatalf("no creds should fail in handshake: %+v", none)
	}
}

func TestCheckDeadProxy(t *testing.T) {
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := ln.Addr().String()
	ln.Close()
	h, p := splitAddr(t, addr)
	res := Check(context.Background(), proxy.Proxy{Protocol: "socks5", Host: h, Port: p}, "http://example.com/", 2*time.Second)
	if res.OK || res.Stage != "handshake" {
		t.Fatalf("expected handshake failure: %+v", res)
	}
}

func TestExtractIP(t *testing.T) {
	cases := map[string]string{
		"1.2.3.4":                  "1.2.3.4",
		"fl=x\nip=5.6.7.8\nloc=US": "5.6.7.8",
		`{"ip":"9.9.9.9"}`:         "9.9.9.9",
		"ip=2001:db8::1\n":         "2001:db8::1",
		"nothing here":             "",
	}
	for in, want := range cases {
		if got := ExtractIP(in); got != want {
			t.Errorf("%q: got %q want %q", in, got, want)
		}
	}
}

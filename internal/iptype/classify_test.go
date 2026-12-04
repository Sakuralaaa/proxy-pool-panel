package iptype

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestClassifyOrg(t *testing.T) {
	cases := []struct {
		org, want string
	}{
		{"DigitalOcean, LLC", Datacenter},
		{"Hetzner Online GmbH", Datacenter},
		{"OVH SAS", Datacenter},
		{"Contabo GmbH", Datacenter},
		{"Shenzhen Tencent Computer Systems Company Limited", Datacenter},
		{"Hangzhou Alibaba Advertising Co.,Ltd.", Datacenter},
		{"Some Random VPS Provider", Datacenter},
		{"XYZ Cloud Computing Ltd", Datacenter},
		{"Acme Colocation Services", Datacenter},
		{"China Telecom IDC", Datacenter}, // 机房关键词优先于运营商名
		{"T-Mobile USA, Inc.", Mobile},
		{"Cellco Partnership DBA Verizon Wireless", Mobile},
		{"Reliance Jio Infocomm Limited", Mobile},
		{"PT Telekomunikasi Selular", Residential}, // 不含移动关键词时按运营商处理
		{"Telkomsel", Mobile},
		{"Comcast Cable Communications, LLC", Residential},
		{"Deutsche Telekom AG", Residential},
		{"Chinanet", Residential},
		{"China Unicom Beijing Province Network", Residential},
		{"Korea Telecom", Residential},
		{"Vietnam Posts and Telecommunications Group", Residential},
		{"Charter Communications Inc", Residential},
		{"Acme Fiber Broadband", Residential},
		{"PT Master Star Network", Residential},
		{"Limited Liability Company \"TTK-Svyaz\"", Residential},
		{"PJSC Moscow city telephone network", Residential},
		{"Space Exploration Technologies Corporation", Residential},
		{"DataWagon LLC", Datacenter},
		{"Emerald Onion", Datacenter},
		{"Kingstar(HK)Technology Limited", Datacenter},
		{"", Unknown},
		{"Zorglub Ltd", Unknown},
	}
	for _, c := range cases {
		if got := ClassifyOrg(c.org).Type; got != c.want {
			t.Errorf("ClassifyOrg(%q)=%s want %s", c.org, got, c.want)
		}
	}
}

func TestClassifyPriority(t *testing.T) {
	l := &Lists{DCASN: map[uint]bool{64500: true}}
	l.DCv4 = newRangeSet(parseCIDRList(strings.NewReader("203.0.113.0/24\n# comment\n198.51.100.7\n2001:db8::/32\n"), nil))

	// ASN 列表命中：即使组织名像家宽也判机房
	r := l.Classify(net.ParseIP("192.0.2.1"), 64500, "Example Broadband")
	if r.Type != Datacenter || r.Source != "asn-list" || r.Confidence < 80 {
		t.Fatalf("asn-list: %+v", r)
	}
	// 网段命中
	r = l.Classify(net.ParseIP("203.0.113.55"), 64999, "Example Telecom")
	if r.Type != Datacenter || r.Source != "cidr-list" {
		t.Fatalf("cidr-list: %+v", r)
	}
	r = l.Classify(net.ParseIP("198.51.100.7"), 0, "")
	if r.Type != Datacenter {
		t.Fatalf("single ip: %+v", r)
	}
	r = l.Classify(net.ParseIP("198.51.100.8"), 0, "")
	if r.Type != Unknown {
		t.Fatalf("outside: %+v", r)
	}
	// 内置 ASN
	if r = l.Classify(net.ParseIP("192.0.2.2"), 7922, ""); r.Type != Residential || r.Source != "builtin" {
		t.Fatalf("builtin residential: %+v", r)
	}
	if r = l.Classify(net.ParseIP("192.0.2.2"), 21928, ""); r.Type != Mobile {
		t.Fatalf("builtin mobile: %+v", r)
	}
	if r = l.Classify(net.ParseIP("192.0.2.2"), 16509, ""); r.Type != Datacenter {
		t.Fatalf("builtin dc: %+v", r)
	}
	// 关键词兜底
	if r = l.Classify(net.ParseIP("192.0.2.3"), 65001, "Foo Hosting Ltd"); r.Type != Datacenter || r.Source != "org-keyword" {
		t.Fatalf("keyword: %+v", r)
	}
	// nil 列表也能工作
	var nl *Lists
	if r = nl.Classify(net.ParseIP("192.0.2.3"), 0, "Foo Telecom"); r.Type != Residential {
		t.Fatalf("nil lists: %+v", r)
	}
	if r = nl.Classify(nil, 0, ""); r.Type != Unknown || r.Confidence != 0 {
		t.Fatalf("empty: %+v", r)
	}
}

func TestParseASNList(t *testing.T) {
	m := map[uint]bool{}
	n := parseASNList(strings.NewReader("ASN,Entity\n1442,\"Surehosting\"\nAS3223 # VOXILITY\n# x\n\nas 12\n  AS64501\n"), m)
	if n != 3 || !m[1442] || !m[3223] || !m[64501] {
		t.Fatalf("n=%d m=%v", n, m)
	}
}

const rirSample = `2|apnic|20261203|1|19830613|20261202|+1000
apnic|*|ipv4|*|1|summary
apnic|CN|ipv4|1.0.1.0|256|20110414|allocated|A92E1062
apnic|JP|ipv4|1.0.16.0|4096|20110412|allocated|A92D9378
apnic|HK|ipv4|1.0.32.0|8192|20110412|allocated|A92D9378
apnic||ipv4|1.0.64.0|256||available|
apnic|AU|asn|173|1|20020801|allocated|A91A7381
apnic|JP|ipv6|2001:200::|35|19990813|allocated|A91A7381
apnic|ZZ|ipv4|1.0.128.0|256||reserved|
`

func TestRegDB(t *testing.T) {
	var b regBuilder
	if n := b.addRIR(strings.NewReader(rirSample)); n != 4 {
		t.Fatalf("parsed %d", n)
	}
	db := b.build()
	cases := map[string]string{
		"1.0.1.0":         "CN",
		"1.0.1.255":       "CN",
		"1.0.2.0":         "",
		"1.0.20.1":        "JP",
		"1.0.63.255":      "HK",
		"1.0.64.1":        "",
		"1.0.128.1":       "",
		"2001:200:1::1":   "JP",
		"2001:200:2000::": "",
		"8.8.8.8":         "",
	}
	for ip, want := range cases {
		if got := db.Country(net.ParseIP(ip)); got != want {
			t.Errorf("Country(%s)=%q want %q", ip, got, want)
		}
	}
	var nilDB *RegDB
	if nilDB.Country(net.ParseIP("1.0.1.1")) != "" {
		t.Fatal("nil db")
	}
}

func TestNativeOf(t *testing.T) {
	cases := []struct {
		geo, reg string
		want     int
	}{
		{"US", "US", NativeYes},
		{"us", "US", NativeYes},
		{"HK", "US", NativeBroadcast},
		{"", "US", NativeUnknown},
		{"US", "", NativeUnknown},
		{"-", "US", NativeUnknown},
		{"DE", "EU", NativeUnknown},
		{"GB", "UK", NativeYes},
	}
	for _, c := range cases {
		if got := NativeOf(c.geo, c.reg); got != c.want {
			t.Errorf("NativeOf(%q,%q)=%d want %d", c.geo, c.reg, got, c.want)
		}
	}
}

func TestRangeSetMerge(t *testing.T) {
	rs := newRangeSet(parseCIDRList(strings.NewReader("10.0.0.0/24\n10.0.1.0/24\n10.0.0.128/25\n192.168.0.0/16\n"), nil))
	if rs.Len() != 2 {
		t.Fatalf("len=%d", rs.Len())
	}
	for ip, want := range map[string]bool{"10.0.0.0": true, "10.0.1.255": true, "10.0.2.0": false, "192.168.255.255": true, "9.255.255.255": false} {
		if got := rs.Contains(ipv4ToU32(net.ParseIP(ip))); got != want {
			t.Errorf("%s=%v", ip, got)
		}
	}
}

func TestValidType(t *testing.T) {
	for in, want := range map[string]string{"家宽": Residential, "DC": Datacenter, "机房": Datacenter, "mobile": Mobile, "未知": Unknown} {
		if got, ok := ValidType(in); !ok || got != want {
			t.Errorf("%s -> %s", in, got)
		}
	}
	if _, ok := ValidType("foo"); ok {
		t.Fatal("foo")
	}
}

// TestDBEnsureFallback 用本地 HTTP 服务模拟数据源：第一个地址失败时使用镜像；全部失败时保留旧文件。
func TestDBEnsureFallback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/bad"):
			http.Error(w, "nope", 500)
		case strings.HasSuffix(r.URL.Path, "asn"):
			w.Write([]byte(strings.Repeat("AS64500 # x\n", 12)))
		case strings.HasSuffix(r.URL.Path, "cidr"):
			w.Write([]byte(strings.Repeat("203.0.113.0/24\n", 12)))
		case strings.HasSuffix(r.URL.Path, "rir"):
			w.Write([]byte(strings.Repeat("apnic|JP|ipv4|203.0.113.0|256|20110412|allocated|X\n", 12)))
		}
	}))
	defer srv.Close()
	old := datasets
	defer func() { datasets = old }()
	datasets = []dataset{
		{"a.txt", "asn", "a", []string{srv.URL + "/bad/asn", srv.URL + "/ok/asn"}},
		{"c.txt", "cidr", "c", []string{srv.URL + "/ok/cidr"}},
		{"r.txt", "rir", "r", []string{srv.URL + "/ok/rir"}},
	}
	dir := t.TempDir()
	d := New(dir)
	if !d.Ensure(context.Background()) {
		t.Fatal("expected load")
	}
	st := d.Status()
	if !st.Loaded || st.DCASNs != 1 || st.DCRanges != 1 || st.RIRRanges != 12 {
		t.Fatalf("status %+v", st)
	}
	if r := d.Classify("203.0.113.9", 1, ""); r.Type != Datacenter {
		t.Fatalf("classify %+v", r)
	}
	if d.RegCountry("203.0.113.9") != "JP" {
		t.Fatal("reg")
	}
	// 第二次：文件新鲜，不重新下载，不重新加载
	if d.Ensure(context.Background()) {
		t.Fatal("should not reload fresh data")
	}
	// 源全部失败 + 文件过期：保留旧文件，新实例仍能加载
	datasets = []dataset{{"a.txt", "asn", "a", []string{srv.URL + "/bad/asn"}}}
	os.Chtimes(filepath.Join(dir, "a.txt"), oldTime(), oldTime())
	d2 := New(dir)
	if !d2.Ensure(context.Background()) || d2.Status().LastError == "" || d2.Status().DCASNs != 1 {
		t.Fatalf("fallback status %+v", d2.Status())
	}
}

func oldTime() time.Time { return time.Now().Add(-RefreshEvery - time.Hour) }

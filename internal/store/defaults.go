package store

// DefaultSource 是内置订阅源。UpstreamChecked=true 表示上游声称已做存活检测；
// false 表示上游未检测或检测方式未知（“未经上游检测”），存活率通常更低。
// 所有地址均于 2026-12-04 验证可访问并返回数据。
type DefaultSource struct {
	Name            string
	URL             string
	Protocol        string
	UpstreamChecked bool
	Enabled         bool
	Note            string
}

// DefaultSources 内置源列表。
var DefaultSources = []DefaultSource{
	// —— SOCKS5（上游已检测）——
	{"monosans", "https://raw.githubusercontent.com/monosans/proxy-list/main/proxies/socks5.txt", "socks5", true, true, "每小时更新，上游已检测"},
	{"proxifly", "https://cdn.jsdelivr.net/gh/proxifly/free-proxy-list@main/proxies/protocols/socks5/data.txt", "socks5", true, true, "jsDelivr 镜像"},
	{"ProxyScrape (GitHub)", "https://raw.githubusercontent.com/ProxyScrape/free-proxy-list/main/proxies/protocols/socks5/data.txt", "socks5", true, true, ""},
	{"proxmint", "https://raw.githubusercontent.com/proxmint/free-proxy-list/main/proxies/socks5.txt", "socks5", true, true, ""},
	{"proxio-io", "https://raw.githubusercontent.com/proxio-io/proxy-list/main/socks5.txt", "socks5", true, true, ""},
	{"hproxy-com", "https://raw.githubusercontent.com/hproxy-com/free-proxy-list/main/socks5.txt", "socks5", true, true, ""},
	{"iplocate", "https://raw.githubusercontent.com/iplocate/free-proxy-list/main/protocols/socks5.txt", "socks5", true, true, ""},
	{"litportnet", "https://raw.githubusercontent.com/litportnet/free-proxy-list/live/proxies/socks5.txt", "socks5", true, true, ""},
	{"fmw86 alive", "https://raw.githubusercontent.com/fmw86/free-proxy-pool/main/socks5_alive.txt", "socks5", true, true, ""},
	{"Skillter ProxyGather", "https://raw.githubusercontent.com/Skillter/ProxyGather/master/proxies/working-proxies-socks5.txt", "socks5", true, true, ""},
	{"gproxynet", "https://raw.githubusercontent.com/gproxynet/free-proxy-list/main/socks5.txt", "socks5", true, true, "条目较少"},
	{"hookzof socks5_list", "https://raw.githubusercontent.com/hookzof/socks5_list/master/proxy.txt", "socks5", true, true, ""},
	{"elliottophellia checked", "https://raw.githubusercontent.com/elliottophellia/proxylist/master/results/socks5/global/socks5_checked.txt", "socks5", true, true, ""},
	{"ProxyScrape API", "https://api.proxyscrape.com/v4/free-proxy-list/get?request=display_proxies&protocol=socks5&proxy_format=protocolipport&format=text", "socks5", true, true, "官方 API"},

	// —— SOCKS5（未经上游检测 / 检测方式未知）——
	{"TheSpeedX", "https://raw.githubusercontent.com/TheSpeedX/PROXY-List/master/socks5.txt", "socks5", false, true, "未经上游检测，量大"},
	{"vakhov fresh", "https://raw.githubusercontent.com/vakhov/fresh-proxy-list/master/socks5.txt", "socks5", false, true, "未经上游检测"},
	{"roosterkid", "https://raw.githubusercontent.com/roosterkid/openproxylist/main/SOCKS5_RAW.txt", "socks5", false, true, "未经上游检测"},
	{"zloi-user hideip.me", "https://raw.githubusercontent.com/zloi-user/hideip.me/main/socks5.txt", "socks5", false, true, "未经上游检测"},
	{"sunny9577", "https://raw.githubusercontent.com/sunny9577/proxy-scraper/master/generated/socks5_proxies.txt", "socks5", false, true, "未经上游检测"},
	{"ALIILAPRO", "https://raw.githubusercontent.com/ALIILAPRO/Proxy/main/socks5.txt", "socks5", false, true, "未经上游检测"},
	{"mmpx12", "https://raw.githubusercontent.com/mmpx12/proxy-list/master/socks5.txt", "socks5", false, true, "未经上游检测"},
	{"dpangestuw", "https://raw.githubusercontent.com/dpangestuw/Free-Proxy/main/socks5_proxies.txt", "socks5", false, true, "未经上游检测"},
	{"Anonym0usWork1221", "https://raw.githubusercontent.com/Anonym0usWork1221/Free-Proxies/main/proxy_files/socks5_proxies.txt", "socks5", false, true, "未经上游检测"},
	{"databay-labs", "https://raw.githubusercontent.com/databay-labs/free-proxy-list/master/socks5.txt", "socks5", false, true, "未经上游检测"},
	{"Zaeem20", "https://raw.githubusercontent.com/Zaeem20/FREE_PROXIES_LIST/master/socks5.txt", "socks5", false, true, "未经上游检测"},
	{"proxy-list.download", "https://www.proxy-list.download/api/v1/get?type=socks5", "socks5", false, true, "未经上游检测"},
	{"ErcinDedeoglu", "https://raw.githubusercontent.com/ErcinDedeoglu/proxies/main/proxies/socks5.txt", "socks5", false, false, "未经上游检测，3 万+ 条且更新较慢，默认关闭"},

	// —— 可选：SOCKS4 / HTTP（默认关闭）——
	{"monosans socks4", "https://raw.githubusercontent.com/monosans/proxy-list/main/proxies/socks4.txt", "socks4", true, false, "SOCKS4，默认关闭"},
	{"monosans http", "https://raw.githubusercontent.com/monosans/proxy-list/main/proxies/http.txt", "http", true, false, "HTTP，默认关闭"},
	{"TheSpeedX socks4", "https://raw.githubusercontent.com/TheSpeedX/PROXY-List/master/socks4.txt", "socks4", false, false, "SOCKS4，未经上游检测，默认关闭"},
	{"TheSpeedX http", "https://raw.githubusercontent.com/TheSpeedX/PROXY-List/master/http.txt", "http", false, false, "HTTP，未经上游检测，默认关闭"},
}

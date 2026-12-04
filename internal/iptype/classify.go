// Package iptype 给出口 IP 打标签：家宽 / 机房 / 移动（ip_type），以及原生 / 广播（native）。
//
// 全部使用免费离线数据，不需要任何付费接口或许可证密钥：
//   - 机房 ASN：X4BNet/lists_vpn 的 input/datacenter/ASN.txt、brianhama/bad-asn-list
//   - 机房网段：X4BNet/lists_vpn 的 output/datacenter/ipv4.txt、jhassine/server-ip-addresses 的 datacenters.txt（含各大云厂商官方网段）
//   - 注册国家：五大 RIR（ARIN / RIPE NCC / APNIC / LACNIC / AFRINIC）的 delegated-extended 统计文件
//   - 以及 ASN 组织名关键词与少量内置常见 ASN
//
// 判断是启发式的，只能作参考。
package iptype

import (
	"net"
	"regexp"
	"strings"
)

// 类型取值。
const (
	Residential = "residential" // 家宽
	Datacenter  = "datacenter"  // 机房
	Mobile      = "mobile"      // 移动网络
	Unknown     = "unknown"     // 未知
)

// 原生/广播取值（与数据库 native 列一致）。
const (
	NativeUnknown   = -1
	NativeBroadcast = 0
	NativeYes       = 1
)

// Result 是一次分类结果。
type Result struct {
	Type       string // residential / datacenter / mobile / unknown
	Confidence int    // 0-100
	Source     string // asn-list / cidr-list / builtin / org-keyword / none
}

// ValidType 判断是否为合法类型名，并接受中文与简写别名。返回规范名。
func ValidType(s string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "residential", "res", "isp", "home", "broadband", "家宽", "住宅":
		return Residential, true
	case "datacenter", "dc", "hosting", "idc", "机房", "数据中心":
		return Datacenter, true
	case "mobile", "cellular", "mob", "移动", "蜂窝":
		return Mobile, true
	case "unknown", "none", "未知":
		return Unknown, true
	}
	return "", false
}

// 组织名关键词。按「机房 → 移动 → 家宽」的顺序匹配。
var (
	reDatacenter  = regexp.MustCompile(`(?i)(hosting|\bhost\b|hoster|host[a-z]*\.|cloud|server|datacent(er|re)|data[ -]cent(er|re)|\bdc\b|\bidc\b|\bvps\b|vds|colo(cation)?\b|dedicated|virtual|compute|\baws\b|amazon|google|microsoft|azure|digitalocean|linode|akamai|vultr|choopa|hetzner|\bovh|contabo|leaseweb|m247|datacamp|alibaba|aliyun|tencent|huawei cloud|oracle|scaleway|online s\.a\.s|cdn77|cloudflare|fastly|\bcdn\b|serverion|psychz|quadranet|colocrossing|hostinger|ionos|\bdatapacket|gcore|g-core|zenlayer|cogent|hurricane electric|selectel|timeweb|aeza|\bfranTech|buyvm|racknerd|dmit|bandwagon|it7|kamatera|netcup|stark industries|pq hosting|\bvirtua|\bnforce|worldstream|serverius|melbicom|ucloud|kingsoft|baidu|bytedance|volcano|cnservers|\bdatabank|equinix|rackspace|softlayer|ibm cloud|internet ?data ?center|\bisp ?hosting|dataline|datawagon|emerald onion|\btor\b|tor exit|\bvpn\b|proxy|proxies|edgeflow|antbox|kingstar|akari networks|turing group|sculk|gmo-z\.com|\bcolo\b|\bnoc\b|anycast|\bcdn|vpsquan|bulletproof|offshore)`)
	reMobile      = regexp.MustCompile(`(?i)(mobile|mobil\b|mobilink|wireless|cellular|\bcell\b|\blte\b|\b[345]g\b|\bgsm\b|t-mobile|tmobile|cellco|vodafone|\bmts\b|megafon|beeline|vimpelcom|tele2|\bjio\b|airtel|telkomsel|indosat|\bxl axiata|smartfren|globe telecom|smart communications|\bdtac\b|\bais\b|advanced info|true move|viettel|mobifone|vinaphone|safaricom|\bmtn\b|\bzain\b|ooredoo|turkcell|avea|claro|movistar|\btim\b|\bnextel|digicel|\bkcell|ucell|\bntt docomo|docomo|kddi|\bau\b one|softbank mobile|rakuten mobile|sk telecom|lg uplus|\bjazz\b|\bzong\b|telenor|grameenphone|robi axiata|banglalink|maxis|celcom|\bdigi\b|u mobile|\bstarhub|singtel mobile|\boptus|three\b|hutchison|\b3 hk|csl\b|smartone|chunghwa telecom mobile|far eastone|taiwan mobile|china mobile|cmcc|china unicom mobile|china telecom mobile)`)
	reResidential = regexp.MustCompile(`(?i)(telecom|telekom|telecomunica|telecomunicações|telecomunicaciones|telekomunik|telefonica|telefónica|telenet|telmex|telus|\bbell\b|comcast|charter|spectrum|cox communications|verizon|at&t|\batt\b|centurylink|lumen|frontier|windstream|mediacom|optimum|altice|cablevision|rogers|\bshaw\b|videotron|virgin media|\bbt\b|british telecommunications|sky broadband|talktalk|orange|\bsfr\b|free sas|proxad|bouygues|deutsche telekom|vodafone kabel|unitymedia|kabel|liberty global|ziggo|\bkpn\b|swisscom|sunrise|proximus|fastweb|wind tre|iliad|rostelecom|\ber-telecom|ertelecom|\bmgts\b|ukrtelecom|kyivstar|turk telekom|ttnet|superonline|chinanet|china telecom|china unicom|unicom|china netcom|cernet|\bcmnet|hinet|chunghwa|korea telecom|\bkt corporation|sk broadband|lg dacom|lg powercomm|ntt|\bocn\b|so-net|\bbiglobe|nifty|jcom|j:com|\bk-opticom|pldt|converge ict|true internet|triple t|\b3bb\b|tot public|\bcat telecom|vnpt|fpt telecom|tm net|telekom malaysia|unifi|\bstarhub|singnet|m1 limited|pccw|netvigator|hkbn|hong kong broadband|bharti|bsnl|\bmtnl\b|act fibernet|hathway|tikona|\bptcl\b|nayatel|\bbtcl\b|telmex|\bnet servicos|\bvivo\b|oi s\.?a|\bgvt\b|\bcantv|\bcnt\b|\bnetlife|\btigo\b|millicom|\bmovistar|\bentel|\bantel\b|telecentro|fibertel|cablevision|\bte data|\betisalat|\bstc\b|saudi telecom|\bmobily|emirates integrated|maroc telecom|algerie telecom|tunisie telecom|\btelkom\b|\bmweb|vodacom|\bcable\b|broadband|fiber|fibre|\bftth|\bdsl\b|\badsl|\bxdsl|internet service provider|\bisp\b|communications?\b|telecommunications?|\btelco\b|\bpt\.? telekomunikasi|\bbiznet|\bfirst media|\blink net|\bmyrepublic|\bcitic telecom|\bsuddenlink|\bwow!|wideopenwest|\bgoogle fiber|\bstarlink|spacex|space exploration)`)
	// 弱信号：小型 ISP 常见的命名，置信度更低
	reISPLike = regexp.MustCompile(`(?i)(internet|online\b|\bnet\b|\bnetwork|\blink\b|connect|\blan\b|wi-?fi|\bwisp\b|fibra|svyaz|telephone|iletisim|komunikasi|telematika|nusantara|utilities|student|residential|versatel|\bkabel|\bcatv|\btv\b|televis)`)
)

// ClassifyOrg 只用组织名关键词分类；未命中返回 Unknown。
func ClassifyOrg(org string) Result {
	o := strings.TrimSpace(org)
	if o == "" {
		return Result{Type: Unknown, Source: "none"}
	}
	switch {
	case reDatacenter.MatchString(o):
		return Result{Type: Datacenter, Confidence: 70, Source: "org-keyword"}
	case reMobile.MatchString(o):
		return Result{Type: Mobile, Confidence: 65, Source: "org-keyword"}
	case reResidential.MatchString(o):
		return Result{Type: Residential, Confidence: 60, Source: "org-keyword"}
	case reISPLike.MatchString(o):
		return Result{Type: Residential, Confidence: 45, Source: "org-keyword"}
	}
	return Result{Type: Unknown, Source: "none"}
}

// 内置常见 ASN（下载失败时也能工作）。
var builtinASN = map[uint]string{
	// 机房 / 云
	16509: Datacenter, 14618: Datacenter, 8987: Datacenter, // Amazon
	15169: Datacenter, 396982: Datacenter, 19527: Datacenter, // Google
	8075: Datacenter, 8068: Datacenter, // Microsoft
	13335: Datacenter, 209242: Datacenter, // Cloudflare
	14061: Datacenter, 63949: Datacenter, 20473: Datacenter, 16276: Datacenter, 24940: Datacenter,
	51167: Datacenter, 60781: Datacenter, 28753: Datacenter, 9009: Datacenter, 212238: Datacenter,
	31898: Datacenter, 45102: Datacenter, 37963: Datacenter, 132203: Datacenter, 45090: Datacenter,
	136907: Datacenter, 55990: Datacenter, 138915: Datacenter, 135377: Datacenter, 23724: Datacenter,
	58466: Datacenter, 38365: Datacenter, 55967: Datacenter, 396356: Datacenter, 62240: Datacenter,
	36352: Datacenter, 8100: Datacenter, 46664: Datacenter, 53667: Datacenter, 35916: Datacenter,
	40065: Datacenter, 25820: Datacenter, 21859: Datacenter, 199524: Datacenter, 202425: Datacenter,
	210644: Datacenter, 44477: Datacenter, 49505: Datacenter, 9370: Datacenter, 12876: Datacenter,
	// 家宽 / ISP
	4134: Residential, 4837: Residential, 4812: Residential, 17816: Residential, 17621: Residential,
	4808: Residential, 7922: Residential, 701: Residential, 7018: Residential, 209: Residential,
	20115: Residential, 22773: Residential, 6128: Residential, 5650: Residential, 3320: Residential,
	3215: Residential, 2856: Residential, 5089: Residential, 6830: Residential, 1136: Residential,
	3352: Residential, 3269: Residential, 12322: Residential, 6805: Residential, 12389: Residential,
	8402: Residential, 9121: Residential, 4766: Residential, 9318: Residential, 3786: Residential,
	17858: Residential, 4713: Residential, 2516: Residential, 17676: Residential, 3462: Residential,
	9924: Residential, 4760: Residential, 9269: Residential, 45899: Residential, 18403: Residential,
	7552: Residential, 45758: Residential, 23969: Residential, 9299: Residential, 4788: Residential,
	17552: Residential, 7713: Residential, 24560: Residential, 9829: Residential, 8452: Residential,
	28573: Residential, 18881: Residential, 27699: Residential, 8151: Residential, 7303: Residential,
	10318: Residential, 11664: Residential, 6147: Residential, 812: Residential, 852: Residential,
	577: Residential, 5384: Residential, 25019: Residential, 39891: Residential,
	// 移动网络
	21928: Mobile, 22394: Mobile, 20057: Mobile, 6167: Mobile, 9808: Mobile, 56040: Mobile,
	56041: Mobile, 56042: Mobile, 56044: Mobile, 56046: Mobile, 56047: Mobile, 24445: Mobile,
	9644: Mobile, 45609: Mobile, 55836: Mobile, 23693: Mobile, 4761: Mobile, 24203: Mobile,
	9605: Mobile, 30722: Mobile, 12430: Mobile, 25255: Mobile, 8359: Mobile, 31213: Mobile,
	16345: Mobile, 12958: Mobile, 29975: Mobile, 16135: Mobile,
}

// Lists 是下载得到的机房 ASN 与网段数据（可为空）。
type Lists struct {
	DCASN map[uint]bool
	DCv4  *RangeSet
}

// Classify 依次使用：机房 ASN 列表 → 机房网段 → 内置 ASN → 组织名关键词。
func (l *Lists) Classify(ip net.IP, asn uint, org string) Result {
	if l != nil {
		if asn > 0 && l.DCASN[asn] {
			return Result{Type: Datacenter, Confidence: 90, Source: "asn-list"}
		}
		if v4 := ip.To4(); v4 != nil && l.DCv4 != nil && l.DCv4.Contains(ipv4ToU32(v4)) {
			return Result{Type: Datacenter, Confidence: 85, Source: "cidr-list"}
		}
	}
	if t, ok := builtinASN[asn]; ok && asn > 0 {
		c := 85
		if t == Residential {
			c = 75
		}
		return Result{Type: t, Confidence: c, Source: "builtin"}
	}
	r := ClassifyOrg(org)
	if r.Type == Unknown && asn == 0 && org == "" {
		r.Source = "none"
	}
	return r
}

// NativeOf 比较地理位置国家与注册国家：相同为原生，不同为广播，任一缺失为未知。
func NativeOf(geoCC, regCC string) int {
	g, r := normCC(geoCC), normCC(regCC)
	if g == "" || r == "" {
		return NativeUnknown
	}
	if g == r {
		return NativeYes
	}
	return NativeBroadcast
}

func normCC(cc string) string {
	cc = strings.ToUpper(strings.TrimSpace(cc))
	if len(cc) != 2 || cc == "ZZ" || cc == "XX" || cc == "EU" || cc == "AP" || cc == "--" {
		return ""
	}
	// 英国在 RIR 中是 GB，部分库写 UK
	if cc == "UK" {
		return "GB"
	}
	return cc
}

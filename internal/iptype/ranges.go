package iptype

import (
	"bufio"
	"encoding/binary"
	"io"
	"net"
	"sort"
	"strconv"
	"strings"
)

func ipv4ToU32(ip net.IP) uint32 { return binary.BigEndian.Uint32(ip.To4()) }

// RangeSet 是合并后的有序 IPv4 区间集合。
type RangeSet struct{ s, e []uint32 }

type span struct{ s, e uint32 }

// NewRangeSet 由任意区间构建（自动排序合并）。
func newRangeSet(sp []span) *RangeSet {
	sort.Slice(sp, func(i, j int) bool { return sp[i].s < sp[j].s })
	rs := &RangeSet{}
	for _, x := range sp {
		n := len(rs.s)
		if n > 0 && uint64(x.s) <= uint64(rs.e[n-1])+1 {
			if x.e > rs.e[n-1] {
				rs.e[n-1] = x.e
			}
			continue
		}
		rs.s = append(rs.s, x.s)
		rs.e = append(rs.e, x.e)
	}
	return rs
}

// Len 返回区间数。
func (r *RangeSet) Len() int {
	if r == nil {
		return 0
	}
	return len(r.s)
}

// Contains 判断是否包含。
func (r *RangeSet) Contains(v uint32) bool {
	if r == nil || len(r.s) == 0 {
		return false
	}
	i := sort.Search(len(r.s), func(i int) bool { return r.s[i] > v }) - 1
	return i >= 0 && v <= r.e[i]
}

// parseCIDRList 解析每行一个 IPv4 CIDR / IP 的列表（# 后为注释）。
func parseCIDRList(rd io.Reader, out []span) []span {
	sc := bufio.NewScanner(rd)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if i := strings.IndexAny(line, "#;"); i >= 0 {
			line = line[:i]
		}
		line = strings.TrimSpace(line)
		if line == "" || strings.Contains(line, ":") {
			continue
		}
		if !strings.Contains(line, "/") {
			line += "/32"
		}
		_, n, err := net.ParseCIDR(line)
		if err != nil || n.IP.To4() == nil {
			continue
		}
		ones, _ := n.Mask.Size()
		s := ipv4ToU32(n.IP)
		e := s | uint32((uint64(1)<<(32-ones))-1)
		out = append(out, span{s, e})
	}
	return out
}

// parseASNList 解析 ASN 列表，兼容 "AS123 # name"、"123,Name"（CSV，首行表头）、纯数字。
func parseASNList(rd io.Reader, out map[uint]bool) int {
	sc := bufio.NewScanner(rd)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	n := 0
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || line[0] == '#' {
			continue
		}
		f := strings.FieldsFunc(line, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '#' })
		if len(f) == 0 {
			continue
		}
		v := strings.TrimPrefix(strings.ToUpper(strings.Trim(f[0], `"`)), "AS")
		a, err := strconv.ParseUint(v, 10, 32)
		if err != nil || a == 0 {
			continue
		}
		out[uint(a)] = true
		n++
	}
	return n
}

// ---------------- RIR 注册国家 ----------------

// RegDB 是 RIR delegated-extended 的注册国家索引。
type RegDB struct {
	v4s, v4e []uint32
	v4cc     []uint16
	v6s, v6e []uint64 // 只取高 64 位
	v6cc     []uint16
}

func packCC(cc string) uint16 { return uint16(cc[0])<<8 | uint16(cc[1]) }
func unpackCC(v uint16) string {
	return string([]byte{byte(v >> 8), byte(v)})
}

type regRow struct {
	s, e uint64
	cc   uint16
}

// regBuilder 累积多个 RIR 文件后一次构建。
type regBuilder struct{ v4, v6 []regRow }

// addRIR 解析一份 delegated-extended 文件（只保留 allocated/assigned 的 ipv4/ipv6 行）。
func (b *regBuilder) addRIR(rd io.Reader) int {
	sc := bufio.NewScanner(rd)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	n := 0
	for sc.Scan() {
		line := sc.Text()
		if line == "" || line[0] == '#' {
			continue
		}
		f := strings.Split(line, "|")
		if len(f) < 7 {
			continue
		}
		cc, typ, start, val, status := strings.ToUpper(f[1]), f[2], f[3], f[4], f[6]
		if len(cc) != 2 || cc == "ZZ" || (status != "allocated" && status != "assigned") {
			continue
		}
		switch typ {
		case "ipv4":
			ip := net.ParseIP(start).To4()
			cnt, err := strconv.ParseUint(val, 10, 64)
			if ip == nil || err != nil || cnt == 0 {
				continue
			}
			s := uint64(ipv4ToU32(ip))
			e := s + cnt - 1
			if e > 0xFFFFFFFF {
				e = 0xFFFFFFFF
			}
			b.v4 = append(b.v4, regRow{s, e, packCC(cc)})
			n++
		case "ipv6":
			ip := net.ParseIP(start)
			pl, err := strconv.Atoi(val)
			if ip == nil || ip.To4() != nil || err != nil || pl < 1 || pl > 128 {
				continue
			}
			hi := binary.BigEndian.Uint64(ip.To16()[:8])
			var e uint64
			if pl >= 64 {
				e = hi
			} else {
				e = hi | (^uint64(0) >> uint(pl))
			}
			b.v6 = append(b.v6, regRow{hi, e, packCC(cc)})
			n++
		}
	}
	return n
}

func (b *regBuilder) build() *RegDB {
	db := &RegDB{}
	sort.Slice(b.v4, func(i, j int) bool { return b.v4[i].s < b.v4[j].s })
	for _, r := range b.v4 {
		db.v4s = append(db.v4s, uint32(r.s))
		db.v4e = append(db.v4e, uint32(r.e))
		db.v4cc = append(db.v4cc, r.cc)
	}
	sort.Slice(b.v6, func(i, j int) bool { return b.v6[i].s < b.v6[j].s })
	for _, r := range b.v6 {
		db.v6s = append(db.v6s, r.s)
		db.v6e = append(db.v6e, r.e)
		db.v6cc = append(db.v6cc, r.cc)
	}
	return db
}

// Len 返回条目数。
func (db *RegDB) Len() int {
	if db == nil {
		return 0
	}
	return len(db.v4s) + len(db.v6s)
}

// Country 返回 IP 的注册国家（未找到为空）。
func (db *RegDB) Country(ip net.IP) string {
	if db == nil || ip == nil {
		return ""
	}
	if v4 := ip.To4(); v4 != nil {
		v := ipv4ToU32(v4)
		i := sort.Search(len(db.v4s), func(i int) bool { return db.v4s[i] > v }) - 1
		// 区间之间互不重叠（RIR 数据如此），向前最多看几条以防万一
		for k := i; k >= 0 && k > i-4; k-- {
			if v >= db.v4s[k] && v <= db.v4e[k] {
				return unpackCC(db.v4cc[k])
			}
		}
		return ""
	}
	ip16 := ip.To16()
	if ip16 == nil {
		return ""
	}
	v := binary.BigEndian.Uint64(ip16[:8])
	i := sort.Search(len(db.v6s), func(i int) bool { return db.v6s[i] > v }) - 1
	for k := i; k >= 0 && k > i-4; k-- {
		if v >= db.v6s[k] && v <= db.v6e[k] {
			return unpackCC(db.v6cc[k])
		}
	}
	return ""
}

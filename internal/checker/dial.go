// Package checker 负责通过代理建立连接、检测可用性以及测速。
package checker

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/Sakuralaaa/proxy-pool-panel/internal/proxy"
)

// HandshakeError 表示在代理握手阶段失败（第一步）。
type HandshakeError struct{ Err error }

func (e *HandshakeError) Error() string { return "握手失败: " + e.Err.Error() }
func (e *HandshakeError) Unwrap() error { return e.Err }

// Dial 通过代理 p 连接 target(host:port)。远端域名由代理解析（等同 socks5h）。
func Dial(ctx context.Context, p proxy.Proxy, target string, timeout time.Duration) (net.Conn, error) {
	d := net.Dialer{Timeout: timeout}
	conn, err := d.DialContext(ctx, "tcp", p.Addr())
	if err != nil {
		return nil, &HandshakeError{fmt.Errorf("连接代理: %w", err)}
	}
	deadline := time.Now().Add(timeout)
	if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}
	_ = conn.SetDeadline(deadline)
	var c net.Conn = conn
	switch p.Protocol {
	case proxy.SOCKS5:
		err = socks5Connect(conn, p, target)
	case proxy.SOCKS4:
		err = socks4Connect(conn, p, target)
	case proxy.HTTP:
		c, err = httpConnect(conn, p, target)
	default:
		err = fmt.Errorf("不支持的协议 %q", p.Protocol)
	}
	if err != nil {
		conn.Close()
		return nil, &HandshakeError{err}
	}
	_ = conn.SetDeadline(time.Time{})
	return c, nil
}

func splitTarget(target string) (string, uint16, error) {
	host, ps, err := net.SplitHostPort(target)
	if err != nil {
		return "", 0, err
	}
	port, err := strconv.Atoi(ps)
	if err != nil || port <= 0 || port > 65535 {
		return "", 0, fmt.Errorf("端口无效: %s", ps)
	}
	return host, uint16(port), nil
}

var socks5Replies = map[byte]string{
	1: "一般性失败", 2: "规则不允许", 3: "网络不可达", 4: "主机不可达",
	5: "连接被拒绝", 6: "TTL 过期", 7: "不支持的命令", 8: "不支持的地址类型",
}

func socks5Connect(c net.Conn, p proxy.Proxy, target string) error {
	host, port, err := splitTarget(target)
	if err != nil {
		return err
	}
	// 方法协商
	if p.User != "" {
		_, err = c.Write([]byte{5, 2, 0, 2})
	} else {
		_, err = c.Write([]byte{5, 1, 0})
	}
	if err != nil {
		return err
	}
	var buf [262]byte
	if _, err = io.ReadFull(c, buf[:2]); err != nil {
		return fmt.Errorf("读取方法协商: %w", err)
	}
	if buf[0] != 5 {
		return fmt.Errorf("不是 SOCKS5 服务 (ver=%d)", buf[0])
	}
	switch buf[1] {
	case 0:
	case 2:
		if p.User == "" {
			return errors.New("代理要求认证但未提供用户名密码")
		}
		if len(p.User) > 255 || len(p.Pass) > 255 {
			return errors.New("用户名或密码过长")
		}
		req := []byte{1, byte(len(p.User))}
		req = append(req, p.User...)
		req = append(req, byte(len(p.Pass)))
		req = append(req, p.Pass...)
		if _, err = c.Write(req); err != nil {
			return err
		}
		if _, err = io.ReadFull(c, buf[:2]); err != nil {
			return fmt.Errorf("读取认证结果: %w", err)
		}
		if buf[1] != 0 {
			return errors.New("用户名密码认证失败")
		}
	case 0xff:
		return errors.New("没有可接受的认证方式")
	default:
		return fmt.Errorf("不支持的认证方式 %d", buf[1])
	}
	// CONNECT
	req := []byte{5, 1, 0}
	if ip := net.ParseIP(host); ip != nil {
		if v4 := ip.To4(); v4 != nil {
			req = append(req, 1)
			req = append(req, v4...)
		} else {
			req = append(req, 4)
			req = append(req, ip.To16()...)
		}
	} else {
		if len(host) > 255 {
			return errors.New("域名过长")
		}
		req = append(req, 3, byte(len(host)))
		req = append(req, host...)
	}
	req = binary.BigEndian.AppendUint16(req, port)
	if _, err = c.Write(req); err != nil {
		return err
	}
	if _, err = io.ReadFull(c, buf[:4]); err != nil {
		return fmt.Errorf("读取 CONNECT 响应: %w", err)
	}
	if buf[1] != 0 {
		msg := socks5Replies[buf[1]]
		if msg == "" {
			msg = fmt.Sprintf("代码 %d", buf[1])
		}
		return fmt.Errorf("CONNECT 被拒绝: %s", msg)
	}
	var n int
	switch buf[3] {
	case 1:
		n = 4
	case 4:
		n = 16
	case 3:
		if _, err = io.ReadFull(c, buf[:1]); err != nil {
			return err
		}
		n = int(buf[0])
	default:
		return fmt.Errorf("未知地址类型 %d", buf[3])
	}
	if _, err = io.ReadFull(c, buf[:n+2]); err != nil {
		return err
	}
	return nil
}

func socks4Connect(c net.Conn, p proxy.Proxy, target string) error {
	host, port, err := splitTarget(target)
	if err != nil {
		return err
	}
	req := []byte{4, 1}
	req = binary.BigEndian.AppendUint16(req, port)
	ip := net.ParseIP(host)
	useDomain := ip == nil || ip.To4() == nil
	if useDomain {
		req = append(req, 0, 0, 0, 1) // SOCKS4a
	} else {
		req = append(req, ip.To4()...)
	}
	req = append(req, p.User...)
	req = append(req, 0)
	if useDomain {
		req = append(req, host...)
		req = append(req, 0)
	}
	if _, err = c.Write(req); err != nil {
		return err
	}
	var buf [8]byte
	if _, err = io.ReadFull(c, buf[:]); err != nil {
		return fmt.Errorf("读取 SOCKS4 响应: %w", err)
	}
	if buf[1] != 0x5a {
		return fmt.Errorf("SOCKS4 请求被拒绝 (0x%x)", buf[1])
	}
	return nil
}

type bufConn struct {
	net.Conn
	r *bufio.Reader
}

func (b *bufConn) Read(p []byte) (int, error) { return b.r.Read(p) }

func httpConnect(c net.Conn, p proxy.Proxy, target string) (net.Conn, error) {
	req := "CONNECT " + target + " HTTP/1.1\r\nHost: " + target + "\r\nUser-Agent: proxy-pool-panel\r\n"
	if p.User != "" {
		req += "Proxy-Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte(p.User+":"+p.Pass)) + "\r\n"
	}
	req += "\r\n"
	if _, err := io.WriteString(c, req); err != nil {
		return nil, err
	}
	br := bufio.NewReader(c)
	resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodConnect})
	if err != nil {
		return nil, fmt.Errorf("读取 CONNECT 响应: %w", err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("CONNECT 返回 %s", resp.Status)
	}
	if br.Buffered() > 0 {
		return &bufConn{Conn: c, r: br}, nil
	}
	return c, nil
}

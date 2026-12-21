// 文件说明：netguard.go — 出站网络防护（SSRF），供宿主 MCP 客户端与本地 CLI 共用
//
// 用法
//
//	transport := (mcp.NetPolicy{}).NewGuardedTransport()
//	if mcp.IsBlockedIP(ip) { /* 拒绝 */ }
//
// 调用架构
//
//	[上游] internal/agentbridge（外部 MCP 连接器）、gocloudagent/cli
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gocloudagent/mcp/netguard.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库
//	[同包] client.go, http_transport.go, server.go
//
// 主要符号
//
//	type NetPolicy struct{…}
//	var ErrBlockedAddress
//	func IsBlockedIP(ip net.IP) bool
//	func (p NetPolicy) CheckURL(raw string) (*url.URL, error)
//	func (p NetPolicy) DialContext() func(ctx, network, addr) (net.Conn, error)
//	func (p NetPolicy) NewGuardedTransport() *http.Transport
//	func (p NetPolicy) NewGuardedClient() *http.Client
//
// 防护分三层：
//   - CheckURL：scheme 白名单、禁止 userinfo、host 非空；
//   - DialContext：在 Dialer.Control 里校验**实际连接 IP**（挡 DNS rebinding）；
//   - NewGuardedClient：禁止重定向、TLS ≥ 1.2、不复用连接（IP 校验不被连接池绕过）。
//
// AllowPrivate=true 只放行私网/回环（本机 CLI 显式 opt-in），永远不放行未指定地址与组播。

package mcp

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"time"
)

// NetPolicy 是出站网络策略。零值：只允许 https 与 http、拒绝私网。
type NetPolicy struct {
	// AllowPrivate 放行回环 / 私网 / 链路本地地址（局域网服务）；默认拒绝。
	AllowPrivate bool
	// HTTPSOnly 为真时拒绝 http://。
	HTTPSOnly bool
	// Timeout 是单次请求超时；零值 30 秒。
	Timeout time.Duration
}

// ErrBlockedAddress 表示目标地址被出站策略拒绝。
var ErrBlockedAddress = errors.New("address is not allowed by network policy")

// CheckURL 做请求前的静态校验（不解析 DNS；IP 校验在连接时做）。
func (p NetPolicy) CheckURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return nil, fmt.Errorf("invalid url: %w", err)
	}
	switch strings.ToLower(u.Scheme) {
	case "https":
	case "http":
		if p.HTTPSOnly {
			return nil, errors.New("http urls are disabled; use https")
		}
	default:
		return nil, fmt.Errorf("unsupported scheme %q", u.Scheme)
	}
	if u.User != nil {
		return nil, errors.New("urls with userinfo are not allowed")
	}
	if u.Hostname() == "" {
		return nil, errors.New("url host is empty")
	}
	// 字面量 IP 提前拦截，错误更清楚；域名在连接时校验。
	if ip := net.ParseIP(u.Hostname()); ip != nil && p.blocked(ip) {
		return nil, fmt.Errorf("%w: %s", ErrBlockedAddress, ip)
	}
	return u, nil
}

func (p NetPolicy) blocked(ip net.IP) bool {
	if ip == nil || ip.IsUnspecified() || ip.IsMulticast() {
		return true
	}
	if v4 := ip.To4(); v4 != nil && v4[0] == 0 {
		return true
	}
	if p.AllowPrivate {
		return false
	}
	return IsBlockedIP(ip)
}

// specialNets 是标准库 IsPrivate / IsLoopback 等不覆盖、但同样不该被出站请求触达的网段：
// 共享地址空间（含阿里云元数据 100.100.100.200）、基准测试网段、IETF 协议分配、保留段与广播。
var specialNets = mustParseCIDRs("100.64.0.0/10", "198.18.0.0/15", "192.0.0.0/24", "240.0.0.0/4", "64:ff9b:1::/48")

func mustParseCIDRs(cidrs ...string) []*net.IPNet {
	out := make([]*net.IPNet, 0, len(cidrs))
	for _, c := range cidrs {
		_, n, err := net.ParseCIDR(c)
		if err != nil {
			panic(err) // 常量表，写错即启动期暴露
		}
		out = append(out, n)
	}
	return out
}

// nat64Net 是 NAT64 知名前缀 64:ff9b::/96，后 4 字节内嵌一个 IPv4。
var nat64Net = mustParseCIDRs("64:ff9b::/96")[0]

// IsBlockedIP 判定回环 / 私网 / 链路本地（含云元数据 169.254.169.254）/ 组播 / 未指定 / 0.0.0.0/8，
// 以及 specialNets 与内嵌私网 IPv4 的 NAT64 地址（64:ff9b::a00:1 即 10.0.0.1）。
func IsBlockedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsInterfaceLocalMulticast() ||
		ip.IsMulticast() || ip.IsUnspecified() {
		return true
	}
	if v4 := ip.To4(); v4 != nil && v4[0] == 0 {
		return true
	}
	for _, n := range specialNets {
		if n.Contains(ip) {
			return true
		}
	}
	if nat64Net.Contains(ip) {
		return IsBlockedIP(ip.To16()[12:])
	}
	return false
}

// DialContext 返回按本策略校验连接 IP 的拨号函数。
func (p NetPolicy) DialContext() func(ctx context.Context, network, addr string) (net.Conn, error) {
	dialer := &net.Dialer{
		Timeout: 10 * time.Second,
		Control: func(network, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			ip := net.ParseIP(host)
			if ip == nil {
				return fmt.Errorf("cannot resolve %q", host)
			}
			if p.blocked(ip) {
				return fmt.Errorf("%w: %s", ErrBlockedAddress, ip)
			}
			return nil
		},
	}
	return dialer.DialContext
}

// NewGuardedTransport 返回加固的 Transport（不复用连接、TLS ≥ 1.2、拨号校验 IP）。
func (p NetPolicy) NewGuardedTransport() *http.Transport {
	return &http.Transport{
		DisableKeepAlives: true,
		TLSClientConfig:   &tls.Config{MinVersion: tls.VersionTLS12},
		DialContext:       p.DialContext(),
		Proxy:             nil,
	}
}

// NewGuardedClient 返回禁止重定向的加固客户端。
func (p NetPolicy) NewGuardedClient() *http.Client {
	timeout := p.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	return &http.Client{
		Transport: p.NewGuardedTransport(),
		Timeout:   timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			// 禁止跟随重定向：SSRF 最常用的绕过手段；调用方看到 3xx 自行决定。
			return http.ErrUseLastResponse
		},
	}
}

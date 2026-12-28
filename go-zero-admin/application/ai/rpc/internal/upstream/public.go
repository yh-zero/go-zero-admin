package upstream

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// IsGlobalUnicast 也包括私网和部分特殊用途地址。IPv6 只接受公网单播段，
// 排除 IANA 特殊用途、文档、转换和隧道地址，另排除云平台虚拟服务地址。
var (
	globalIPv6      = netip.MustParsePrefix("2000::/3")
	specialNetworks = []netip.Prefix{
		netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
		netip.MustParsePrefix("168.63.129.16/32"), // Azure 平台虚拟地址
		netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"),
		netip.MustParsePrefix("192.31.196.0/24"), netip.MustParsePrefix("192.52.193.0/24"),
		netip.MustParsePrefix("192.88.99.0/24"), netip.MustParsePrefix("192.175.48.0/24"),
		netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("198.51.100.0/24"),
		netip.MustParsePrefix("203.0.113.0/24"), netip.MustParsePrefix("240.0.0.0/4"),
		netip.MustParsePrefix("2001::/23"), netip.MustParsePrefix("2001:db8::/32"),
		netip.MustParsePrefix("2002::/16"), netip.MustParsePrefix("2620:4f:8000::/48"),
		netip.MustParsePrefix("3fff::/20"),
	}
)

func publicIP(addr netip.Addr) bool {
	if addr.Zone() != "" {
		return false
	}
	addr = addr.Unmap()
	if !addr.IsGlobalUnicast() || addr.IsPrivate() || (addr.Is6() && !globalIPv6.Contains(addr)) {
		return false
	}
	for _, prefix := range specialNetworks {
		if prefix.Contains(addr) {
			return false
		}
	}
	return true
}

// 域名使用 ASCII 标签（国际化域名使用 Punycode），不让非常规数字地址或单标签主机名进入解析。
var publicName = regexp.MustCompile(`^(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?[.])+[a-z](?:[a-z0-9-]{0,61}[a-z0-9])?$`)

func publicHost(base string) string {
	if len(base) > 512 || strings.ContainsAny(base, "?#%\\") {
		return ""
	}
	u, err := url.Parse(strings.TrimRight(base, "/"))
	if err != nil || u.Scheme != "https" || u.User != nil || u.Host == "" || strings.HasSuffix(u.Host, ":") ||
		u.RawPath != "" || (u.Path != "" && path.Clean(u.Path) != u.Path) {
		return ""
	}
	if port := u.Port(); port != "" {
		if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
			return ""
		}
	}
	host := u.Hostname()
	bracketed := strings.HasPrefix(u.Host, "[")
	if ip, err := netip.ParseAddr(host); err == nil {
		if bracketed != ip.Is6() || !publicIP(ip) {
			return ""
		}
		return host
	}
	name := strings.ToLower(strings.TrimSuffix(host, "."))
	if bracketed || len(name) > 253 || !publicName.MatchString(name) || strings.HasSuffix(name, ".localhost") ||
		strings.HasSuffix(name, ".local") || strings.HasSuffix(name, ".internal") {
		return ""
	}
	return host
}

// PublicBase 仅检查地址格式和 IP 字面量，不发起 DNS 查询。
func PublicBase(base string) bool { return publicHost(base) != "" }

type publicDialer struct {
	lookup func(context.Context, string, string) ([]netip.Addr, error)
	dial   func(context.Context, string, string) (net.Conn, error)
}

var publicNetwork = publicDialer{
	lookup: net.DefaultResolver.LookupNetIP,
	dial:   (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
}

func (d publicDialer) resolve(ctx context.Context, host string) ([]netip.Addr, error) {
	addrs, err := d.lookup(ctx, "ip", host)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil || len(addrs) == 0 {
		return nil, errConnection
	}
	for _, ip := range addrs {
		if !publicIP(ip) {
			return nil, ErrConfig
		}
	}
	return addrs, nil
}

// CheckPublicBase 保存前预检全部解析结果，不能用这次结果替代建连时的校验。
func CheckPublicBase(ctx context.Context, base string) error {
	host := publicHost(base)
	if host == "" {
		return ErrConfig
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	_, err := publicNetwork.resolve(ctx, host)
	return err
}

func (d publicDialer) dialContext(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, ErrConfig
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	addrs, err := d.resolve(ctx, host)
	if err != nil {
		return nil, err
	}
	// 只拨已检查的数字地址，避免再次解析。HTTP Host、TLS SNI 和证书验证仍使用原域名。
	for _, addr := range addrs {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		ip := addr.Unmap()
		conn, err := d.dial(ctx, network, net.JoinHostPort(ip.String(), port))
		if err != nil {
			continue
		}
		remote, ok := conn.RemoteAddr().(*net.TCPAddr)
		if !ok || remote.AddrPort().Addr().Unmap() != ip {
			conn.Close()
			return nil, ErrConfig
		}
		return conn, nil
	}
	return nil, errConnection
}

// 公网连接池与受信地址隔离，不能通过环境代理绕开对实际目标的限制。
var publicHTTP = &http.Client{
	CheckRedirect: transport.CheckRedirect,
	Transport: &http.Transport{
		DialContext:           publicNetwork.dialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          100,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: time.Second,
	},
}

// NewPublic 创建仅能访问公网 HTTPS 的客户端，实际建连时再次检查全部 IP。
func NewPublic(cfg Config, protocol string) (*Client, error) {
	if !PublicBase(cfg.BaseURL) {
		return nil, ErrConfig
	}
	return newClient(cfg, protocol, publicHTTP)
}

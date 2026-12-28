package upstream

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestPublicBase(t *testing.T) {
	for _, base := range []string{
		"https://ai.example.test", "https://Ai.Example.test:8443/custom/v1/", "https://xn--fsq.example.test",
		"https://8.8.8.8", "https://[::ffff:8.8.8.8]", "https://[2001:4860:4860::8888]:443/v1",
	} {
		client, err := NewPublic(Config{Platform: "dify", BaseURL: base, APIKey: "dummy"}, "dify")
		if !PublicBase(base) || err != nil || client.httpClient != publicHTTP {
			t.Fatal("合法公网地址未使用独立的安全传输")
		}
	}
	for _, base := range []string{
		"", "http://ai.example.test", "ftp://ai.example.test", "https://", "https:///path", "https://ai.example.test:",
		"https://ai.example.test:65536", "https://ai.example.test:0", "https://ai.example.test:notaport",
		"https://user@ai.example.test", "https://ai.example.test?", "https://ai.example.test?q=1", "https://ai.example.test#",
		"https://ai.example.test/a/../b", "https://ai.example.test/%2e", "https://ai.example.test/a//b", "https://ai.example.test/a b",
		"https://ai.example.test/a\\b", "https://ai.example.test/" + strings.Repeat("a", 512),
		"https://localhost", "https://api.localhost.", "https://app.local", "https://metadata.google.internal",
		"https://one..example.test", "https://-app.example.test", "https://[ai.example.test]", "https://[8.8.8.8]",
		"https://127.1", "https://2130706433", "https://0x7f.0.0.1", "https://0177.0.0.1",
		"https://[2001:4860:4860::8888%25eth0]", "https://2001:4860:4860::8888",
	} {
		if PublicBase(base) {
			t.Error("不应接受非法地址", base)
		}
	}
	for _, host := range []string{
		"0.0.0.1", "10.0.0.1", "100.100.100.200", "127.0.0.1", "168.63.129.16", "169.254.169.254",
		"172.16.0.1", "192.0.0.1", "192.0.2.1", "192.88.99.1", "192.168.1.1", "198.18.0.1",
		"198.51.100.1", "203.0.113.1", "224.0.0.1", "240.0.0.1", "255.255.255.255",
		"[::]", "[::1]", "[::ffff:127.0.0.1]", "[::ffff:a00:1]", "[::127.0.0.1]", "[64:ff9b::a00:1]",
		"[2001::1]", "[2001:db8::1]", "[2002:7f00:1::]", "[3fff::1]", "[fc00::1]", "[fe80::1]", "[ff02::1]",
	} {
		base := "https://" + host
		if PublicBase(base) || CheckPublicBase(t.Context(), base) != ErrConfig {
			t.Errorf("未拒绝非公网地址 %s", host)
		}
		if _, err := NewPublic(Config{Platform: "dify", BaseURL: base, APIKey: "dummy"}, "dify"); err != ErrConfig {
			t.Error("不应为非公网目标构造客户端")
		}
	}
	// 数字地址由标准库直接解析，不访问 DNS。
	if err := CheckPublicBase(t.Context(), "https://8.8.8.8"); err != nil {
		t.Fatal("公网字面量预检失败")
	}
}

func TestPublicRejectsMixedDNS(t *testing.T) {
	public := netip.MustParseAddr("8.8.8.8")
	for _, tc := range []struct {
		ips             []netip.Addr
		lookupErr, want error
	}{
		{nil, nil, errConnection},
		{[]netip.Addr{public}, errors.New("private"), errConnection},
		{[]netip.Addr{public, netip.MustParseAddr("::ffff:10.0.0.1")}, nil, ErrConfig},
		{[]netip.Addr{netip.MustParseAddr("fe80::1"), public}, nil, ErrConfig},
		{[]netip.Addr{public, netip.MustParseAddr("2001:4860::1%eth0")}, nil, ErrConfig},
	} {
		d := publicDialer{
			lookup: func(context.Context, string, string) ([]netip.Addr, error) { return tc.ips, tc.lookupErr },
			dial: func(context.Context, string, string) (net.Conn, error) {
				t.Fatal("未校验全部解析结果就发起了拨号")
				return nil, nil
			},
		}
		if _, err := d.dialContext(t.Context(), "tcp", "ai.example.test:443"); err != tc.want {
			t.Error("非法解析结果未安全拒绝")
		}
	}
}

type probeConn struct {
	net.Conn
	remote net.Addr
}

func (c probeConn) RemoteAddr() net.Addr { return c.remote }

func TestPublicChecksConnectedIP(t *testing.T) {
	client, peer := net.Pipe()
	defer peer.Close()
	defer client.Close()
	d := publicDialer{
		lookup: func(context.Context, string, string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("8.8.8.8")}, nil
		},
		dial: func(context.Context, string, string) (net.Conn, error) {
			return probeConn{client, &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 443}}, nil
		},
	}
	if _, err := d.dialContext(t.Context(), "tcp", "ai.example.test:443"); err != ErrConfig {
		t.Fatal("未拒绝实际对端与校验地址不符的连接")
	}
	peer.SetReadDeadline(time.Now().Add(time.Second))
	if _, err := peer.Read(make([]byte, 1)); err != io.EOF {
		t.Fatal("未关闭目标不符的连接")
	}
}

func TestPublicTransport(t *testing.T) {
	var requests, lookups atomic.Int32
	var changed atomic.Bool
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.TLS == nil || r.TLS.ServerName != "example.com" || r.Host != "example.com" || r.Header.Get("Authorization") != "Bearer dummy" {
			t.Error("未保留 TLS、原始域名或请求鉴权")
		}
		w.Header().Set("Connection", "close")
		switch r.Method + " " + r.URL.Path {
		case "GET /v1/info":
			io.WriteString(w, `{"mode":"chat","name":"应用"}`)
		case "GET /v1/parameters":
			io.WriteString(w, `{"user_input_form":[]}`)
		case "POST /v1/chat-messages":
			io.WriteString(w, `data: {"event":"message","answer":"答","conversation_id":"s"}`+"\n\n"+`data: {"event":"message_end"}`+"\n\n")
		case "GET /redirect/info":
			http.Redirect(w, r, "/v1/info", http.StatusTemporaryRedirect)
		default:
			t.Error("无关请求")
		}
	}))
	s.Config.ErrorLog = log.New(io.Discard, "", 0)
	s.StartTLS()
	defer s.Close()
	// 仅替换测试连接的 DNS 和 TCP，TLS 仍按真实域名验证本地桩证书。
	d := publicDialer{
		lookup: func(_ context.Context, network, host string) ([]netip.Addr, error) {
			lookups.Add(1)
			if network != "ip" || (host != "example.com" && host != "wrong.example.test") {
				t.Error("解析目标不符")
			}
			if changed.Load() {
				return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
			}
			return []netip.Addr{netip.MustParseAddr("::ffff:8.8.8.8")}, nil
		},
		dial: func(ctx context.Context, network, address string) (net.Conn, error) {
			if address != "8.8.8.8:443" {
				t.Error("未固定已验证的数字地址")
				return nil, ErrConfig
			}
			conn, err := new(net.Dialer).DialContext(ctx, network, s.Listener.Addr().String())
			if err != nil {
				return nil, err
			}
			return probeConn{conn, &net.TCPAddr{IP: net.IPv4(8, 8, 8, 8), Port: 443}}, nil
		},
	}
	newPublic := func(base string) *Client {
		t.Helper()
		c, err := NewPublic(Config{Platform: "dify", BaseURL: base, APIKey: "dummy"}, "dify")
		if err != nil {
			t.Fatal(err)
		}
		client := *c.httpClient
		tr := client.Transport.(*http.Transport).Clone()
		if tr.Proxy != nil || tr.DialTLSContext != nil || tr.DialTLS != nil || tr.DialContext == nil || (tr.TLSClientConfig != nil && tr.TLSClientConfig.InsecureSkipVerify) {
			t.Fatal("公网传输可绕过拨号或证书验证")
		}
		tr.DialContext = d.dialContext
		roots := x509.NewCertPool()
		roots.AddCert(s.Certificate())
		tr.TLSClientConfig = &tls.Config{RootCAs: roots}
		client.Transport = tr
		c.httpClient = &client
		t.Cleanup(client.CloseIdleConnections)
		return c
	}
	c := newPublic("https://example.com")
	ctx := t.Context()
	check := func(want error) {
		t.Helper()
		if err := c.Probe(ctx); err != want {
			t.Fatal("连接测试未使用公网传输")
		}
		if _, err := c.Discover(ctx, "", 1, 20); err != want {
			t.Fatal("资源发现未使用公网传输")
		}
		out, err := c.Run(ctx, App{Kind: "chat"}, Input{User: "actor", Query: "问题"}, func(string) error { return nil })
		if err != want || (want == nil && out.Answer != "答") {
			t.Fatal("调用未使用公网传输")
		}
	}
	check(nil)
	if newPublic("https://example.com/redirect").Probe(ctx) != ErrUpstream {
		t.Fatal("不应跟随重定向")
	}
	if newPublic("https://wrong.example.test").Probe(ctx) != errConnection {
		t.Fatal("证书域名不符时不应发送请求")
	}
	changed.Store(true)
	check(ErrConfig)
	if requests.Load() != 5 || lookups.Load() != 9 {
		t.Fatalf("公网请求 %d 次，解析 %d 次", requests.Load(), lookups.Load())
	}
}

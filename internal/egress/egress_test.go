package egress

import (
	"bufio"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestParseRulesAndAllowed(t *testing.T) {
	rules, err := ParseRules(" api.openai.com:443, API.anthropic.com:443,smtp.gmail.com:587, *.tailscale.com:443 ,")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		host string
		port int
		want bool
	}{
		{"api.openai.com", 443, true},
		{"api.anthropic.com", 443, true},
		{"api.anthropic.com.", 443, true},
		{"smtp.gmail.com", 587, true},
		{"derp1.tailscale.com", 443, true},
		{"a.b.tailscale.com", 443, true},
		{"api.openai.com", 80, false},
		{"smtp.gmail.com", 465, false},
		{"tailscale.com", 443, false},          // the wildcard needs a subdomain
		{"eviltailscale.com", 443, false},      // not a subdomain
		{"api.openai.com.evil.io", 443, false}, // suffix tricks
		{"openai.com", 443, false},
		{"example.com", 443, false},
	}
	for _, c := range cases {
		if got := Allowed(rules, c.host, c.port); got != c.want {
			t.Errorf("Allowed(%s:%d) = %v, want %v", c.host, c.port, got, c.want)
		}
	}
	for _, bad := range []string{"", ",", "api.openai.com", "api.openai.com:0", "1.2.3.4:443", "*.*.com:443", "a*b.com:443"} {
		if _, err := ParseRules(bad); err == nil {
			t.Errorf("ParseRules(%q) accepted", bad)
		}
	}
}

func TestPublic(t *testing.T) {
	for _, s := range []string{"1.1.1.1", "104.18.32.47", "2606:4700::6810:1"} {
		if !Public(netip.MustParseAddr(s)) {
			t.Errorf("%s should be public", s)
		}
	}
	for _, s := range []string{
		"127.0.0.1", "10.1.2.3", "172.17.0.1", "192.168.1.1", "100.64.0.1", "100.101.102.103",
		"169.254.169.254", "0.0.0.0", "224.0.0.1", "::1", "fd7a:115c:a1e0::1", "fe80::1",
		"::ffff:127.0.0.1", "::ffff:10.0.0.1",
	} {
		if Public(netip.MustParseAddr(s)) {
			t.Errorf("%s should not be public", s)
		}
	}
}

type fakeResolver map[string][]netip.Addr

func (f fakeResolver) LookupNetIP(_ context.Context, _, host string) ([]netip.Addr, error) {
	if a, ok := f[host]; ok {
		return a, nil
	}
	return nil, errors.New("no such host")
}

// echoServer echoes each line it reads, prefixed with "echo: ".
func echoServer(t *testing.T) *net.TCPAddr {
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
			go func() {
				defer c.Close()
				sc := bufio.NewScanner(c)
				for sc.Scan() {
					io.WriteString(c, "echo: "+sc.Text()+"\n")
				}
			}()
		}
	}()
	return ln.Addr().(*net.TCPAddr)
}

func newProxy(t *testing.T, rules string, res fakeResolver, publicOK bool) string {
	t.Helper()
	r, err := ParseRules(rules)
	if err != nil {
		t.Fatal(err)
	}
	p := &Proxy{Rules: r, Resolver: res, Log: slog.New(slog.DiscardHandler)}
	if publicOK {
		p.IsPublic = func(netip.Addr) bool { return true } // the test servers live on loopback
	}
	srv := httptest.NewServer(p)
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestTunnelToAllowedHost(t *testing.T) {
	echo := echoServer(t)
	proxy := newProxy(t, "api.example.test:"+strconv.Itoa(echo.Port), fakeResolver{"api.example.test": {netip.MustParseAddr("127.0.0.1")}}, true)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, err := DialVia(ctx, proxy, "api.example.test:"+strconv.Itoa(echo.Port))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	io.WriteString(conn, "hello\n")
	line, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil || line != "echo: hello\n" {
		t.Fatalf("line=%q err=%v", line, err)
	}
}

func TestRefusals(t *testing.T) {
	echo := echoServer(t)
	port := strconv.Itoa(echo.Port)
	res := fakeResolver{
		"api.example.test":    {netip.MustParseAddr("127.0.0.1")},
		"rebind.example.test": {netip.MustParseAddr("93.184.216.34"), netip.MustParseAddr("10.0.0.5")},
		"meta.example.test":   {netip.MustParseAddr("169.254.169.254")},
	}
	// Real address check: loopback, private, and metadata answers are all refused.
	proxy := newProxy(t, "api.example.test:"+port+",rebind.example.test:443,meta.example.test:80", res, false)
	ctx := context.Background()
	for _, target := range []string{
		"api.example.test:" + port, // resolves to loopback
		"rebind.example.test:443",  // one public, one private answer
		"meta.example.test:80",     // cloud metadata
		"example.com:443",          // not on the list
		"api.example.test:22",      // allowed host, wrong port
		"127.0.0.1:" + port,        // raw address
		"[::1]:" + port,
	} {
		if c, err := DialVia(ctx, proxy, target); err == nil {
			c.Close()
			t.Errorf("CONNECT %s succeeded", target)
		} else if !strings.Contains(err.Error(), "refused") {
			t.Errorf("CONNECT %s: unexpected error %v", target, err)
		}
	}
	// Plain HTTP proxying is not offered.
	req, _ := http.NewRequest("GET", proxy+"/", nil)
	res2, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res2.Body.Close()
	if res2.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("GET through the proxy: %d", res2.StatusCode)
	}
}

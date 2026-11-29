// Package egress is a small HTTP CONNECT proxy with a strict allowlist (R9, S-D5).
//
// The app and its Tailscale sidecar sit on an internal Docker network with no
// route out; this proxy is their only way to reach the internet. It accepts
// only CONNECT requests, only to host:port pairs on the allowlist, and only
// when the name resolves to public internet addresses. It then dials the
// address it checked, so DNS can't be switched to an internal address between
// the check and the connection. It never sees inside the TLS or STARTTLS
// sessions it carries.
package egress

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Rule allows one host (exactly, or "*.example.com" for any subdomain) on one port.
type Rule struct {
	Host string
	Port int
}

// ParseRules parses "host:port,*.domain:port,...".
func ParseRules(s string) ([]Rule, error) {
	var rules []Rule
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(strings.ToLower(part))
		if part == "" {
			continue
		}
		host, portStr, err := net.SplitHostPort(part)
		if err != nil {
			return nil, fmt.Errorf("egress rule %q: %w", part, err)
		}
		port, err := strconv.Atoi(portStr)
		if err != nil || port < 1 || port > 65535 {
			return nil, fmt.Errorf("egress rule %q: bad port", part)
		}
		if host == "" || strings.Contains(strings.TrimPrefix(host, "*."), "*") {
			return nil, fmt.Errorf("egress rule %q: bad host", part)
		}
		if _, err := netip.ParseAddr(host); err == nil {
			return nil, fmt.Errorf("egress rule %q: use host names, not addresses", part)
		}
		rules = append(rules, Rule{Host: host, Port: port})
	}
	if len(rules) == 0 {
		return nil, errors.New("egress: the allowlist is empty")
	}
	return rules, nil
}

// Allowed reports whether host:port matches a rule. host must be lower case.
func Allowed(rules []Rule, host string, port int) bool {
	host = strings.TrimSuffix(host, ".")
	for _, r := range rules {
		if r.Port != port {
			continue
		}
		if suffix, ok := strings.CutPrefix(r.Host, "*"); ok {
			if strings.HasSuffix(host, suffix) && len(host) > len(suffix) {
				return true
			}
		} else if host == r.Host {
			return true
		}
	}
	return false
}

var blocked = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"), // CGNAT, used by the tailnet
	netip.MustParsePrefix("127.0.0.0/8"),
	netip.MustParsePrefix("169.254.0.0/16"), // link-local and cloud metadata
	netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("224.0.0.0/3"), // multicast and reserved
	netip.MustParsePrefix("fc00::/7"),    // unique local, including Tailscale's fd7a:115c:a1e0::/48
	netip.MustParsePrefix("fe80::/10"),
	netip.MustParsePrefix("ff00::/8"),
	netip.MustParsePrefix("::/128"),
	netip.MustParsePrefix("::1/128"),
	netip.MustParsePrefix("64:ff9b::/96"),
}

// Public reports whether ip is an ordinary public internet address.
func Public(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsValid() || !ip.IsGlobalUnicast() {
		return false
	}
	for _, p := range blocked {
		if p.Contains(ip) {
			return false
		}
	}
	return true
}

// Proxy is the CONNECT proxy.
type Proxy struct {
	Rules    []Rule
	Log      *slog.Logger
	Resolver interface {
		LookupNetIP(ctx context.Context, network, host string) ([]netip.Addr, error)
	}
	// IsPublic decides which resolved addresses may be dialled. Tests replace it.
	IsPublic func(netip.Addr) bool
	// MaxConns bounds concurrent tunnels.
	MaxConns int

	once sync.Once
	sem  chan struct{}
}

func (p *Proxy) init() {
	p.once.Do(func() {
		if p.Resolver == nil {
			p.Resolver = net.DefaultResolver
		}
		if p.IsPublic == nil {
			p.IsPublic = Public
		}
		if p.MaxConns <= 0 {
			p.MaxConns = 256
		}
		p.sem = make(chan struct{}, p.MaxConns)
	})
}

// ServeHTTP handles one CONNECT request. Everything else gets 405.
func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p.init()
	if r.Method != http.MethodConnect {
		http.Error(w, "only CONNECT is supported", http.StatusMethodNotAllowed)
		return
	}
	host, portStr, err := net.SplitHostPort(r.Host)
	port, perr := strconv.Atoi(portStr)
	if err != nil || perr != nil {
		http.Error(w, "bad CONNECT target", http.StatusBadRequest)
		return
	}
	host = strings.ToLower(host)
	if !Allowed(p.Rules, host, port) {
		p.Log.Warn("egress_denied", "host", host, "port", port, "reason", "not on the allowlist")
		http.Error(w, "destination not allowed", http.StatusForbidden)
		return
	}
	select {
	case p.sem <- struct{}{}:
		defer func() { <-p.sem }()
	default:
		http.Error(w, "too many connections", http.StatusServiceUnavailable)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	addrs, err := p.Resolver.LookupNetIP(ctx, "ip", host)
	cancel()
	if err != nil || len(addrs) == 0 {
		p.Log.Warn("egress_denied", "host", host, "port", port, "reason", "lookup failed")
		http.Error(w, "lookup failed", http.StatusBadGateway)
		return
	}
	// Every address must be public: a name that mixes public and internal
	// addresses is refused rather than filtered.
	for _, a := range addrs {
		if !p.IsPublic(a) {
			p.Log.Warn("egress_denied", "host", host, "port", port, "reason", "resolves to a non-public address", "addr", a.String())
			http.Error(w, "destination not allowed", http.StatusForbidden)
			return
		}
	}

	var upstream net.Conn
	d := net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	for _, a := range addrs {
		if upstream, err = d.DialContext(r.Context(), "tcp", netip.AddrPortFrom(a, uint16(port)).String()); err == nil {
			break
		}
	}
	if upstream == nil {
		p.Log.Warn("egress_failed", "host", host, "port", port, "error", err.Error())
		http.Error(w, "could not connect", http.StatusBadGateway)
		return
	}
	defer upstream.Close()

	hj, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "hijacking not supported", http.StatusInternalServerError)
		return
	}
	client, buf, err := hj.Hijack()
	if err != nil {
		return
	}
	defer client.Close()
	if _, err := client.Write([]byte("HTTP/1.1 200 Connection established\r\n\r\n")); err != nil {
		return
	}
	start := time.Now()
	p.Log.Info("egress_open", "host", host, "port", port, "addr", upstream.RemoteAddr().String())

	done := make(chan int64, 2)
	go func() { // client -> upstream, including anything already buffered
		n, _ := io.Copy(upstream, buf)
		closeWrite(upstream)
		done <- n
	}()
	go func() { // upstream -> client
		n, _ := io.Copy(client, upstream)
		closeWrite(client)
		done <- n
	}()
	a, b := <-done, <-done
	p.Log.Info("egress_close", "host", host, "port", port, "bytes", a+b, "seconds", int(time.Since(start).Seconds()))
}

func closeWrite(c net.Conn) {
	if cw, ok := c.(interface{ CloseWrite() error }); ok {
		cw.CloseWrite()
	}
}

// DialVia opens a TCP connection to addr ("host:port") through the CONNECT
// proxy at proxyURL ("http://host:port"). The app's SMTP client uses it.
func DialVia(ctx context.Context, proxyURL, addr string) (net.Conn, error) {
	proxyAddr := strings.TrimPrefix(strings.TrimPrefix(proxyURL, "http://"), "https://")
	proxyAddr = strings.TrimSuffix(proxyAddr, "/")
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", proxyAddr)
	if err != nil {
		return nil, fmt.Errorf("egress proxy: %w", err)
	}
	if dl, ok := ctx.Deadline(); ok {
		conn.SetDeadline(dl)
	}
	fmt.Fprintf(conn, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", addr, addr)
	// Read the status line and headers byte by byte, so nothing past them is consumed.
	var head []byte
	one := make([]byte, 1)
	for !strings.HasSuffix(string(head), "\r\n\r\n") {
		if len(head) > 4096 {
			conn.Close()
			return nil, errors.New("egress proxy: response header too long")
		}
		if _, err := conn.Read(one); err != nil {
			conn.Close()
			return nil, fmt.Errorf("egress proxy: %w", err)
		}
		head = append(head, one[0])
	}
	status := strings.SplitN(string(head), "\r\n", 2)[0]
	if f := strings.Fields(status); len(f) < 2 || f[1] != "200" {
		conn.Close()
		return nil, fmt.Errorf("egress proxy refused %s: %s", addr, status)
	}
	conn.SetDeadline(time.Time{})
	return conn, nil
}

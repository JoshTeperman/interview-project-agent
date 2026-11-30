package mail

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"
)

// dialVia opens a TCP connection to addr ("host:port") through the HTTP CONNECT
// proxy at proxyURL ("http://host:port"), the egress proxy in production (M4).
func dialVia(ctx context.Context, proxyURL, addr string) (net.Conn, error) {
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

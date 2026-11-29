// Command egressproxy is the only way out to the internet for the app and its
// Tailscale sidecar (M4, R9). It accepts HTTP CONNECT only, to the host:port
// pairs in EGRESS_ALLOW, and only to public internet addresses. See
// internal/egress.
//
//	EGRESS_ALLOW="api.openai.com:443,api.anthropic.com:443,smtp.gmail.com:587" egressproxy
package main

import (
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/JoshTeperman/interview-project-agent/internal/egress"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	rules, err := egress.ParseRules(os.Getenv("EGRESS_ALLOW"))
	if err != nil {
		log.Error("invalid EGRESS_ALLOW; refusing to start", "error", err.Error())
		os.Exit(2)
	}
	addr := os.Getenv("EGRESS_LISTEN")
	if addr == "" {
		addr = ":3128"
	}
	log.Info("egress proxy listening", "addr", addr, "allow", os.Getenv("EGRESS_ALLOW"))
	srv := &http.Server{Addr: addr, Handler: &egress.Proxy{Rules: rules, Log: log}, ReadHeaderTimeout: 10 * time.Second}
	if err := srv.ListenAndServe(); err != nil {
		log.Error("serve", "error", err.Error())
		os.Exit(1)
	}
}

// Command devserver runs the web app for local development and review: login
// codes are printed to the log instead of emailed, and the model is a scripted
// fake unless -provider says otherwise. Never deploy it.
//
//	go run ./cmd/devserver                       # 127.0.0.1:8090, tiny-kv fixture, fake model
//	go run ./cmd/devserver -theme envato
//	go run ./cmd/devserver -provider anthropic    # real model; needs ANTHROPIC_API_KEY (billed)
//
// Sign in with any address at example.com; the code appears in the log.
// Open it from another machine through an SSH tunnel: ssh -L 8090:127.0.0.1:8090 <host>
// (Port 8090, because nginx already uses 127.0.0.1:8080 on the VPS.)
package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"flag"
	"log/slog"
	"math/big"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/JoshTeperman/interview-project-agent/internal/config"
	"github.com/JoshTeperman/interview-project-agent/internal/devserver"
	"github.com/JoshTeperman/interview-project-agent/internal/llm"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8090", "listen address (keep it on loopback unless inside an isolated network)")
	snap := flag.String("snapshot", "evaluation/fixtures/tiny-kv", "snapshot directory")
	theme := flag.String("theme", config.ThemeNeutral, "UI theme: neutral or envato")
	provider := flag.String("provider", "fake", "fake, openai, or anthropic (real providers are billed)")
	delay := flag.Duration("step-delay", 400*time.Millisecond, "fake model: pause before each reply")
	tlsHosts := flag.String("tls", "", "serve HTTPS with a throwaway self-signed certificate for these comma-separated host names (browser tests)")
	flag.Parse()
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))

	var prov llm.Provider
	if *provider != "fake" {
		key := os.Getenv("OPENAI_API_KEY")
		if *provider == llm.Anthropic {
			key = os.Getenv("ANTHROPIC_API_KEY")
		}
		p, err := llm.New(llm.Options{Provider: *provider, Model: config.DefaultModel(*provider), APIKey: key, MaxOutputTokens: 16000, Timeout: 120 * time.Second})
		if err != nil {
			log.Error("provider", "error", err.Error())
			os.Exit(2)
		}
		prov = p
	}
	app, err := devserver.New(devserver.Options{SnapshotDir: *snap, Theme: *theme, Provider: prov, StepDelay: *delay, Log: log})
	if err != nil {
		log.Error("devserver", "error", err.Error())
		os.Exit(2)
	}
	defer app.Close()
	log.Info("devserver listening; sign in with any address at "+devserver.Domain, "addr", *addr, "provider", *provider, "theme", *theme)
	srv := &http.Server{Addr: *addr, Handler: app.Handler, ReadHeaderTimeout: 10 * time.Second}
	var err2 error
	if *tlsHosts != "" {
		cert, err := selfSigned(strings.Split(*tlsHosts, ","))
		if err != nil {
			log.Error("tls", "error", err.Error())
			os.Exit(2)
		}
		srv.TLSConfig = &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
		err2 = srv.ListenAndServeTLS("", "")
	} else {
		err2 = srv.ListenAndServe()
	}
	if err := err2; err != nil {
		log.Error("serve", "error", err.Error())
		os.Exit(1)
	}
}

// selfSigned makes a short-lived certificate for hosts, kept only in memory.
// The session cookie is Secure (__Host-), so the browser tests need HTTPS just
// as production has it; on 127.0.0.1 plain HTTP works because browsers treat
// localhost as secure.
func selfSigned(hosts []string) (tls.Certificate, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()),
		Subject:      pkix.Name{CommonName: hosts[0]},
		DNSNames:     hosts,
		NotBefore:    time.Now().Add(-time.Minute),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, err
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, nil
}

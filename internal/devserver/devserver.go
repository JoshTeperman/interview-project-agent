// Package devserver builds the full web app for local development and browser
// tests: a fake mailer that keeps login codes, a /__dev/code route to read them,
// and a scripted fake model by default. It is never used by cmd/server, and
// the production image doesn't include cmd/devserver.
package devserver

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/JoshTeperman/interview-project-agent/internal/agent"
	"github.com/JoshTeperman/interview-project-agent/internal/auth"
	"github.com/JoshTeperman/interview-project-agent/internal/chat"
	"github.com/JoshTeperman/interview-project-agent/internal/config"
	"github.com/JoshTeperman/interview-project-agent/internal/llm"
	"github.com/JoshTeperman/interview-project-agent/internal/server"
	"github.com/JoshTeperman/interview-project-agent/internal/snapshot"
)

// Options configures the dev app.
type Options struct {
	SnapshotDir string
	Theme       string        // config.ThemeNeutral or config.ThemeEnvato
	Provider    llm.Provider  // nil means the scripted fake
	StepDelay   time.Duration // fake model: pause before each reply, to make progress visible
	Log         *slog.Logger
}

// App is a running dev app.
type App struct {
	Handler http.Handler
	Mailer  *Mailer
	Config  *config.Config
	close   func()
}

// Close releases the snapshot.
func (a *App) Close() { a.close() }

// Domain is the only email domain the dev app accepts.
const Domain = "example.com"

// New builds the dev app.
func New(opts Options) (*App, error) {
	if opts.Theme == "" {
		opts.Theme = config.ThemeNeutral
	}
	cfg := &config.Config{
		AllowedDomains: []string{Domain}, CodeTTL: 10 * time.Minute, SessionTTL: 12 * time.Hour,
		CodeRequestsPerIPHour: 1000, CodeRequestsPerEmailHour: 1000, VerifyAttemptsPerCode: 5, VerifyPerIPHour: 1000,
		ChatPerSessionMinute: 1000, ChatPerIPMinute: 1000, MaxMessageChars: 2000, SessionTurnCap: 40,
		ToolStepCap: 6, ToolOutputMaxChars: 20000, OverviewMaxChars: 60000,
		QuestionTimeout: 20 * time.Second, ContextMaxInputTokens: 100000, UITheme: opts.Theme,
	}
	snap, err := snapshot.Open(opts.SnapshotDir, snapshot.Limits{MaxToolChars: cfg.ToolOutputMaxChars, MaxOverviewChars: cfg.OverviewMaxChars})
	if err != nil {
		return nil, err
	}
	prov := opts.Provider
	if prov == nil {
		prov = &FakeProvider{Delay: opts.StepDelay}
	}
	mailer := &Mailer{log: opts.Log, codes: map[string]string{}}
	a := auth.New(cfg, mailer, opts.Log, nil)
	srv := server.New(cfg, a, opts.Log)
	c := chat.New(agent.New(snap, cfg.ToolStepCap), prov, nil, opts.Log, chat.Options{
		PerSessionMinute: cfg.ChatPerSessionMinute, PerIPMinute: cfg.ChatPerIPMinute, MaxMessageChars: cfg.MaxMessageChars,
		IdleTTL: cfg.SessionTTL, QuestionTimeout: cfg.QuestionTimeout, ContextMaxInputTokens: cfg.ContextMaxInputTokens,
		TurnTokenBudget: chat.TurnTokenBudget(cfg.ToolStepCap, cfg.ToolOutputMaxChars, cfg.MaxMessageChars),
	}, nil)
	srv.EnableChat(c, snap.Project.Name, snap.Project.StarterQuestions)

	mux := http.NewServeMux()
	mux.Handle("/", srv.Handler())
	mux.HandleFunc("GET /__dev/code", func(w http.ResponseWriter, r *http.Request) {
		code := mailer.Code(strings.ToLower(r.URL.Query().Get("email")))
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"code": code})
	})
	return &App{Handler: mux, Mailer: mailer, Config: cfg, close: func() { snap.Close() }}, nil
}

// Mailer keeps the latest login code per address instead of sending email.
type Mailer struct {
	mu    sync.Mutex
	log   *slog.Logger
	codes map[string]string
}

var codeRe = regexp.MustCompile(`\b\d{6}\b`)

// Send records the code in body for to.
func (m *Mailer) Send(_ context.Context, to, _, body string) error {
	code := codeRe.FindString(body)
	m.mu.Lock()
	m.codes[to] = code
	m.mu.Unlock()
	if m.log != nil {
		m.log.Info("dev_login_code", "email", to, "code", code) // dev only: codes are never logged in production
	}
	return nil
}

// Code returns the latest code sent to email, or "".
func (m *Mailer) Code(email string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.codes[email]
}

// FakeProvider is a scripted model for UI work and browser tests. It calls the
// real tools against the snapshot, then answers with fixed Markdown. Keywords in
// the question pick a scenario:
//
//	"error"    provider error (502)        "refuse"  safety refusal (422)
//	"timeout"  never answers (504)         "long"    reports 95k input tokens, so the next question resets
//	"slow"     longer pauses between steps
type FakeProvider struct {
	Delay time.Duration
}

// Name implements llm.Provider.
func (p *FakeProvider) Name() string { return "fake" }

// Model implements llm.Provider.
func (p *FakeProvider) Model() string { return "fake-scripted" }

// NewConversation implements llm.Provider.
func (p *FakeProvider) NewConversation(string, []llm.ToolDef) llm.Conversation {
	return &fakeConv{p: p}
}

type fakeConv struct {
	p        *FakeProvider
	question string
	step     int
	pending  []llm.ToolResult
}

func (c *fakeConv) AddToolResults(rs []llm.ToolResult) { c.pending = append(c.pending, rs...) }

var plan = []llm.ToolCall{
	{Name: agent.ToolSearch, Args: json.RawMessage(`{"query":"fsync"}`)},
	{Name: agent.ToolRead, Args: json.RawMessage(`{"path":"docs/decisions-log.md"}`)},
	{Name: agent.ToolRead, Args: json.RawMessage(`{"path":"sessions/2026-10-03-build.md"}`)},
}

func (c *fakeConv) Send(ctx context.Context, text string, allowTools bool) (llm.Reply, error) {
	if text != "" {
		c.question, c.step = strings.ToLower(text), 0
	}
	c.pending = nil
	delay := c.p.Delay
	if strings.Contains(c.question, "slow") {
		delay = 1200 * time.Millisecond
	}
	switch {
	case strings.Contains(c.question, "timeout"):
		<-ctx.Done()
		return llm.Reply{}, ctx.Err()
	case strings.Contains(c.question, "refuse"):
		return llm.Reply{}, llm.ErrRefused
	case strings.Contains(c.question, "error"):
		return llm.Reply{}, &llm.APIError{Provider: "fake", Status: 500, Message: "scripted upstream error"}
	}
	select {
	case <-ctx.Done():
		return llm.Reply{}, ctx.Err()
	case <-time.After(delay):
	}
	input := int64(2000 + 1500*c.step)
	if strings.Contains(c.question, "long") {
		input = 95000
	}
	if allowTools && c.step < len(plan) {
		call := plan[c.step]
		call.ID = fmt.Sprintf("call_%d", c.step)
		c.step++
		return llm.Reply{ToolCalls: []llm.ToolCall{call}, Usage: llm.Usage{InputTokens: input}}, nil
	}
	return llm.Reply{Text: answer, Usage: llm.Usage{InputTokens: input, OutputTokens: 180}}, nil
}

const answer = "tiny-kv calls `fsync` after every `put`, so a write is durable once `put` returns (KV-D2, requirement K1).\n\n" +
	"- **Alternative considered:** batching writes, rejected for v1 because durability mattered more than throughput for CLI-sized data (`docs/decisions-log.md:6`).\n" +
	"- **Measured cost:** about 2 ms per `put` on the test laptop, judged acceptable (`sessions/2026-10-03-build.md:3-4`).\n" +
	"- **Later option:** group commit was noted but not built.\n\n" +
	"The snapshot doesn't record any benchmark of batching itself."

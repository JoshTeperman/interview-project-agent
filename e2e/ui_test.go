// Package e2e drives the web UI in headless Chromium (chromedp) against the dev
// server with the tiny-kv fixture and the scripted fake model. It runs only on
// the isolated network that ./run.sh sets up; see compose.yaml.
//
// Order, per the M3 plan: assertions (SSE event order, console errors, axe,
// keyboard), then an accessibility-tree text dump, then screenshots.
package e2e

import (
	"bufio"
	"context"
	"crypto/tls"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chromedp/cdproto/accessibility"
	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
	"github.com/chromedp/chromedp/remote"
)

//go:embed testdata/axe.min.js
var axeSource string

var (
	appURL       = env("APP_URL", "https://webapp:8443")
	appEnvatoURL = env("APP_ENVATO_URL", "https://webapp-envato:8443")
	browserHost  = env("BROWSER_HOST", "browser:9222")
	artifacts    = env("ARTIFACTS", "out/artifacts")
)

// client accepts the dev server's throwaway self-signed certificate. It is
// used only on the isolated test network.
var client = &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{
	TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec // test-only, isolated network
}}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func TestMain(m *testing.M) {
	for _, u := range []string{appURL + "/healthz", appEnvatoURL + "/healthz"} {
		if err := waitHTTP(u, 30*time.Second); err != nil {
			fmt.Fprintln(os.Stderr, "app not ready:", err)
			os.Exit(1)
		}
	}
	os.Exit(m.Run())
}

func waitHTTP(u string, d time.Duration) error {
	deadline := time.Now().Add(d)
	for {
		res, err := client.Get(u)
		if err == nil {
			res.Body.Close()
			if res.StatusCode == 200 {
				return nil
			}
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("%s: %v", u, err)
		}
		time.Sleep(300 * time.Millisecond)
	}
}

// --- HTTP-level checks ------------------------------------------------------

// signIn gets a session cookie through the API, reading the code from the dev server.
// Go's cookie jar won't send Secure cookies over http, so the cookie is handled by hand.
func signIn(t *testing.T, base, email string) string {
	t.Helper()
	post := func(path, body string) *http.Response {
		res, err := client.Post(base+path, "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	post("/api/auth/request", fmt.Sprintf(`{"email":%q}`, email)).Body.Close()
	res := post("/api/auth/verify", fmt.Sprintf(`{"email":%q,"code":%q}`, email, devCode(t, base, email)))
	res.Body.Close()
	for _, ck := range res.Cookies() {
		if ck.Name == "__Host-session" {
			return ck.Name + "=" + ck.Value
		}
	}
	t.Fatalf("no session cookie (status %d)", res.StatusCode)
	return ""
}

type sseEvent struct {
	Name string
	Data map[string]any
}

func stream(t *testing.T, base, cookie, question string) (*http.Response, []sseEvent) {
	t.Helper()
	req, _ := http.NewRequest("POST", base+"/api/chat/stream", strings.NewReader(fmt.Sprintf(`{"message":%q}`, question)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", cookie)
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if !strings.HasPrefix(res.Header.Get("Content-Type"), "text/event-stream") {
		io.Copy(io.Discard, res.Body)
		return res, nil
	}
	var evs []sseEvent
	sc := bufio.NewScanner(res.Body)
	var cur sseEvent
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "event: "):
			cur.Name = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &cur.Data)
		case line == "" && cur.Name != "":
			evs = append(evs, cur)
			cur = sseEvent{}
		}
	}
	return res, evs
}

func names(evs []sseEvent) string {
	var n []string
	for _, e := range evs {
		n = append(n, e.Name)
	}
	return strings.Join(n, ",")
}

func TestSSEEventOrder(t *testing.T) {
	cookie := signIn(t, appURL, "sse@example.com")

	_, evs := stream(t, appURL, cookie, "Why fsync on every put?")
	if got := names(evs); got != "start,step,step,step,answer" {
		t.Fatalf("events = %s", got)
	}
	ans := evs[len(evs)-1].Data
	if !strings.Contains(fmt.Sprint(ans["answer"]), "KV-D2") || len(ans["sources"].([]any)) == 0 {
		t.Fatalf("answer = %v", ans)
	}
	if evs[1].Data["tool"] != "search_files" || evs[2].Data["target"] != "docs/decisions-log.md" {
		t.Fatalf("steps = %v %v", evs[1].Data, evs[2].Data)
	}

	_, evs = stream(t, appURL, cookie, "please error")
	if got := names(evs); got != "start,error" || evs[1].Data["error"] != "llm_error" {
		t.Fatalf("error scenario: %s %v", got, evs)
	}

	res, evs := stream(t, appURL, cookie, "   ")
	if res.StatusCode != 400 || evs != nil {
		t.Fatalf("empty question: status %d, events %v (want a JSON 400, not a stream)", res.StatusCode, evs)
	}

	// The conversation-reset flag arrives in the start event.
	stream(t, appURL, cookie, "a long one")
	_, evs = stream(t, appURL, cookie, "next question")
	if len(evs) == 0 || evs[0].Name != "start" || evs[0].Data["conversation_reset"] != true {
		t.Fatalf("reset: %v", evs)
	}
}

// --- Browser ----------------------------------------------------------------

type action = chromedp.Action[chromedp.Void]

// browser attaches to the headless-shell container. DevTools refuses Host
// headers that aren't an IP or localhost, so the address is resolved first.
func browser(t *testing.T) (context.Context, *problems) {
	t.Helper()
	host, port, _ := net.SplitHostPort(browserHost)
	var ips []string
	var err error
	for i := 0; i < 50; i++ {
		if ips, err = net.LookupHost(host); err == nil {
			if err = waitHTTP("http://"+net.JoinHostPort(ips[0], port)+"/json/version", time.Second); err == nil {
				break
			}
		}
		time.Sleep(300 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("browser not reachable: %v", err)
	}
	actx, cancelA := remote.NewAllocator(context.Background(), "ws://"+net.JoinHostPort(ips[0], port)+"/")
	ctx, cancelC := chromedp.NewContext(actx)
	t.Cleanup(func() { cancelC(); cancelA() })
	if err := chromedp.Do(ctx); err != nil { // attach without a timeout
		t.Fatal(err)
	}

	p := &problems{}
	go func() {
		for msg, err := range chromedp.Console(ctx) {
			if err != nil {
				return
			}
			switch msg.Type {
			case chromedp.ConsoleError, chromedp.ConsoleWarning, chromedp.ConsoleException:
				p.add(fmt.Sprintf("%s: %s %s", msg.Type, msg.Text, msg.URL))
			}
		}
	}()
	return ctx, p
}

// problems collects console errors and warnings, exceptions, and CSP violations.
type problems struct {
	mu   sync.Mutex
	list []string
}

func (p *problems) add(s string) { p.mu.Lock(); p.list = append(p.list, s); p.mu.Unlock() }
func (p *problems) take() []string {
	time.Sleep(200 * time.Millisecond) // let late events arrive
	p.mu.Lock()
	defer p.mu.Unlock()
	l := p.list
	p.list = nil
	return l
}

var failures int

func run(t *testing.T, ctx context.Context, steps ...action) {
	t.Helper()
	c, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if err := chromedp.Do(c, steps...); err != nil {
		failures++
		name := fmt.Sprintf("failure-%d", failures)
		d, cancel2 := context.WithTimeout(ctx, 5*time.Second)
		defer cancel2()
		if png, err := chromedp.Run(d, chromedp.CaptureScreenshot()); err == nil {
			os.WriteFile(filepath.Join(artifacts, name+".png"), png, 0o644)
		}
		if txt, err := chromedp.Run(d, chromedp.Evaluate[string](`location.href + "\nnav=" + performance.getEntriesByType("navigation")[0].type + " started=" + new Date(performance.timeOrigin).toISOString() + " now=" + new Date().toISOString() + "\n\n" + document.body.innerText`)); err == nil {
			os.WriteFile(filepath.Join(artifacts, name+".txt"), []byte(txt), 0o644)
		}
		t.Fatalf("%v (see %s.png and .txt)", err, name)
	}
}

func eval[T any](t *testing.T, ctx context.Context, js string, opts ...chromedp.EvaluateOption) T {
	t.Helper()
	c, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	v, err := chromedp.Run(c, chromedp.Evaluate[T](js, opts...))
	if err != nil {
		t.Fatalf("evaluate %q: %v", js, err)
	}
	return v
}

func viewport(w, h int64, dark bool) action {
	scheme := "light"
	if dark {
		scheme = "dark"
	}
	return chromedp.Steps(
		chromedp.EmulateViewport(w, h, chromedp.EmulateScale(2)),
		chromedp.Func(func(ctx context.Context, _ *chromedp.Target) error {
			_, err := chromedp.Call(ctx, emulation.SetEmulatedMedia, emulation.SetEmulatedMediaParams{
				Features: []*emulation.MediaFeature{{Name: "prefers-color-scheme", Value: scheme}},
			})
			return err
		}),
	)
}

// devCode reads the latest login code from the dev server. The app sends the
// code email in the background (001-D11), so it polls until the code exists.
func devCode(t *testing.T, base, email string) string {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		res, err := client.Get(base + "/__dev/code?email=" + email)
		if err != nil {
			t.Fatal(err)
		}
		var c struct{ Code string }
		json.NewDecoder(res.Body).Decode(&c)
		res.Body.Close()
		if c.Code != "" {
			return c.Code
		}
		if time.Now().After(deadline) {
			t.Fatalf("no login code for %s", email)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func browserSignIn(t *testing.T, ctx context.Context, base, email string) {
	t.Helper()
	run(t, ctx,
		chromedp.Navigate(base+"/login"),
		chromedp.WaitVisible(chromedp.CSS("#email")),
		chromedp.SendKeys(chromedp.CSS("#email"), email),
		chromedp.Click(chromedp.CSS("#email-form button")),
		chromedp.WaitVisible(chromedp.CSS("#code")),
	)
	run(t, ctx,
		chromedp.SendKeys(chromedp.CSS("#code"), devCode(t, base, email)),
		chromedp.Click(chromedp.CSS("#code-form button.btn-primary")),
		chromedp.WaitVisible(chromedp.CSS("#composer")),
		chromedp.WaitVisible(chromedp.CSS(".starter")),
	)
}

type axeViolation struct {
	ID     string   `json:"id"`
	Impact string   `json:"impact"`
	Help   string   `json:"help"`
	Nodes  []string `json:"nodes"`
}

func axeCheck(t *testing.T, ctx context.Context, label string) {
	t.Helper()
	eval[bool](t, ctx, axeSource+";true")
	out := eval[string](t, ctx, `axe.run(document, {resultTypes: ["violations"]}).then(r => JSON.stringify(r.violations.map(v => ({id: v.id, impact: v.impact, help: v.help, nodes: v.nodes.map(n => n.target.join(" "))}))))`, chromedp.EvalAwaitPromise)
	os.WriteFile(filepath.Join(artifacts, "axe-"+label+".json"), []byte(out), 0o644)
	var vs []axeViolation
	json.Unmarshal([]byte(out), &vs)
	for _, v := range vs {
		t.Errorf("axe %s: %s (%s): %s at %v", label, v.ID, v.Impact, v.Help, v.Nodes)
	}
}

func noProblems(t *testing.T, p *problems, when string) {
	t.Helper()
	for _, s := range p.take() {
		t.Errorf("%s: %s", when, s)
	}
}

func TestBrowser(t *testing.T) {
	if err := os.MkdirAll(artifacts, 0o755); err != nil {
		t.Fatal(err)
	}
	ctx, probs := browser(t)
	run(t, ctx, viewport(1280, 800, false))

	t.Run("assertions", func(t *testing.T) {
		// Login page: nothing about the project before sign-in.
		run(t, ctx, chromedp.Navigate(appURL+"/login"), chromedp.WaitVisible(chromedp.CSS("#email")))
		if body := eval[string](t, ctx, `document.body.innerText`); strings.Contains(body, "tiny-kv") {
			t.Errorf("project name on the login page")
		}
		axeCheck(t, ctx, "login")

		browserSignIn(t, ctx, appURL, "ui@example.com")
		if got := eval[string](t, ctx, `document.querySelector(".project-name").textContent`); got != "tiny-kv" {
			t.Errorf("header = %q", got)
		}
		if n := eval[int](t, ctx, `document.querySelectorAll(".starter").length`); n != 3 {
			t.Errorf("starters = %d", n)
		}
		if eval[bool](t, ctx, `!!document.getElementById("loading") || document.getElementById("main").hasAttribute("aria-busy")`) {
			t.Errorf("page-load placeholder still showing after load")
		}

		// Waiting state: right after sending, before the first lookup.
		run(t, ctx, chromedp.SendKeys(chromedp.CSS("#question"), "slow question"), pressEnter(false), chromedp.WaitVisible(chromedp.CSS(".progress")))
		if v := eval[string](t, ctx, `document.getElementById("question").value`); v != "" {
			t.Errorf("question box after sending with Enter = %q, want empty", v)
		}
		waiting := map[string]string{
			"phase":        `document.querySelector(".progress .phase").textContent === "Thinking about your question…"`,
			"placeholder":  `document.querySelectorAll(".progress .placeholder-lines .shimmer").length === 3`,
			"card busy":    `document.querySelector(".msg-assistant .card").getAttribute("aria-busy") === "true"`,
			"send busy":    `document.getElementById("send").classList.contains("is-busy") && document.getElementById("send").getAttribute("aria-label") === "Waiting for the answer"`,
			"send blocked": `document.getElementById("send").disabled`,
		}
		for name, js := range waiting {
			if !eval[bool](t, ctx, js) {
				t.Errorf("waiting state: %s", name)
			}
		}
		run(t, ctx, chromedp.WaitVisible(chromedp.CSS(".progress .step")))
		if got := eval[string](t, ctx, `document.querySelector(".progress .phase").textContent`); got != "Looking through the snapshot…" {
			t.Errorf("phase after a lookup = %q", got)
		}
		run(t, ctx, chromedp.WaitVisible(chromedp.CSS(".answer")))
		if eval[bool](t, ctx, `document.getElementById("send").classList.contains("is-busy") || document.getElementById("send").hasAttribute("aria-label")`) {
			t.Errorf("send button still busy after the answer")
		}
		run(t, ctx, chromedp.Click(chromedp.CSS("#new-chat")), chromedp.WaitVisible(chromedp.CSS("#empty")))
		axeCheck(t, ctx, "empty")

		// A starter sends immediately; progress shows each lookup as it happens, then the
		// answer with citations. A MutationObserver records the progress in the page, so
		// the check doesn't race the 250 ms steps.
		eval[bool](t, ctx, `window.__progress = []; new MutationObserver(() => {
			const n = document.querySelectorAll(".progress .step").length;
			const last = window.__progress[window.__progress.length - 1];
			if (n && n !== last && !document.querySelector(".answer")) window.__progress.push(n);
		}).observe(document.getElementById("thread"), {childList: true, subtree: true}); true`)
		run(t, ctx,
			chromedp.Click(chromedp.CSS(".starter")),
			chromedp.WaitVisible(chromedp.CSS(".answer")),
		)
		if got := eval[string](t, ctx, `window.__progress.join(",")`); got != "1,2,3" {
			t.Errorf("live progress steps seen = %q, want 1,2,3", got)
		}
		checks := map[string]string{
			"user bubble":     `document.querySelector(".msg-user .bubble").textContent.startsWith("Why does tiny-kv")`,
			"decision chip":   `[...document.querySelectorAll(".answer .cite-decision")].some(n => n.textContent === "KV-D2")`,
			"file chip":       `[...document.querySelectorAll(".answer .cite-file")].some(n => n.textContent.startsWith("docs/decisions-log.md"))`,
			"sources":         `document.querySelectorAll(".sources .cite-file").length === 2`,
			"lookups summary": `document.querySelector("details.lookups summary").textContent === "3 lookups"`,
			"turns":           `document.getElementById("turns").textContent === "38 questions left"`,
			"empty hidden":    `document.getElementById("empty").hidden`,
			"no raw markdown": `!document.querySelector(".answer").textContent.includes("**")`,
		}
		for name, js := range checks {
			if !eval[bool](t, ctx, js) {
				t.Errorf("after answer: %s", name)
			}
		}
		axeCheck(t, ctx, "answered")

		// Keyboard: Shift+Enter is a newline, Enter sends.
		run(t, ctx, chromedp.Focus(chromedp.CSS("#question")), chromedp.SendKeys(chromedp.CSS("#question"), "line one"),
			pressEnter(true),
			chromedp.SendKeys(chromedp.CSS("#question"), "please error"))
		if v := eval[string](t, ctx, `document.getElementById("question").value`); v != "line one\nplease error" {
			t.Errorf("shift+enter: %q", v)
		}
		run(t, ctx, pressEnter(false), chromedp.WaitVisible(chromedp.CSS(".card-error")))
		if got := eval[string](t, ctx, `document.querySelector(".card-error .error-text").textContent`); !strings.Contains(got, "model service had a problem") {
			t.Errorf("error card = %q", got)
		}
		if !eval[bool](t, ctx, `!!document.querySelector(".card-error button")`) {
			t.Errorf("no Try again button")
		}
		run(t, ctx, chromedp.Navigate(appURL+"/"), chromedp.WaitVisible(chromedp.CSS(".answer")))
		if n := eval[int](t, ctx, `document.querySelectorAll(".msg-user").length`); n != 1 {
			t.Errorf("history after reload: %d questions, want 1 (failed questions aren't kept)", n)
		}

		// Tab order from the top of the page.
		var order []string
		for i := 0; i < 6; i++ {
			run(t, ctx, chromedp.KeyEvent(kb.Tab))
			order = append(order, eval[string](t, ctx, `(() => { const a = document.activeElement; return a.id || a.className || a.tagName; })()`))
		}
		if want := "skip-link,new-chat,logout"; strings.Join(order[:3], ",") != want {
			t.Errorf("tab order starts %v, want %s", order, want)
		}
		if eval[string](t, ctx, `getComputedStyle(document.activeElement).outlineStyle`) == "none" {
			t.Errorf("focused element %q has no visible outline", order[len(order)-1])
		}
		run(t, ctx, chromedp.Focus(chromedp.CSS("#question")), chromedp.KeyEvent(kb.Tab))
		if got := eval[string](t, ctx, `document.activeElement.id`); got != "send" {
			t.Errorf("tab after the question box goes to %q, want send", got)
		}

		run(t, ctx, chromedp.Click(chromedp.CSS("#new-chat")), chromedp.WaitVisible(chromedp.CSS("#empty")))
		noProblems(t, probs, "console")
	})

	t.Run("accessibility tree", func(t *testing.T) {
		showState(t, ctx, appURL, true)
		c, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		res, err := chromedp.Call(c, accessibility.GetFullAXTree, accessibility.GetFullAXTreeParams{})
		if err != nil {
			t.Fatal(err)
		}
		dump := axTree(res.Nodes)
		os.WriteFile(filepath.Join(artifacts, "ax-tree.txt"), []byte(dump), 0o644)
		for _, want := range []string{`banner`, `main`, `textbox "Your question"`, `button "Send"`, `button "New conversation"`, `list "Sources"`, `article "Answer"`, `StaticText "You asked:"`} {
			if !strings.Contains(dump, want) {
				t.Errorf("accessibility tree has no %s", want)
			}
		}
		noProblems(t, probs, "console")
	})

	t.Run("screenshots", func(t *testing.T) {
		shots := []struct {
			name      string
			base      string
			w, h      int64
			dark      bool
			answered  bool
			loginPage bool
			waiting   bool
		}{
			{"laptop-light-waiting", appURL, 1280, 800, false, false, false, true},
			{"phone-dark-waiting", appURL, 390, 844, true, false, false, true},
			{"laptop-light-empty", appURL, 1280, 800, false, false, false, false},
			{"laptop-light-answer", appURL, 1280, 800, false, true, false, false},
			{"laptop-dark-answer", appURL, 1280, 800, true, true, false, false},
			{"phone-light-empty", appURL, 390, 844, false, false, false, false},
			{"phone-light-answer", appURL, 390, 844, false, true, false, false},
			{"phone-dark-answer", appURL, 390, 844, true, true, false, false},
			{"phone-light-login", appURL, 390, 844, false, false, true, false},
			{"laptop-dark-login", appURL, 1280, 800, true, false, true, false},
			{"laptop-envato-answer", appEnvatoURL, 1280, 800, false, true, false, false},
			{"phone-envato-answer", appEnvatoURL, 390, 844, false, true, false, false},
		}
		signedIn := map[string]bool{appURL: true}
		for _, s := range shots {
			run(t, ctx, viewport(s.w, s.h, s.dark))
			if s.loginPage {
				if signedIn[s.base] {
					// Sign out redirects to /login by itself; wait for that instead of navigating
					// at the same time, which would abort one of the two navigations.
					run(t, ctx, chromedp.Navigate(s.base+"/"), chromedp.WaitVisible(chromedp.CSS("#logout")), chromedp.Click(chromedp.CSS("#logout")),
						chromedp.WaitVisible(chromedp.CSS("#email")))
					signedIn[s.base] = false
				} else {
					run(t, ctx, chromedp.Navigate(s.base+"/login"), chromedp.WaitVisible(chromedp.CSS("#email")))
				}
			} else {
				if !signedIn[s.base] {
					browserSignIn(t, ctx, s.base, "shots@example.com")
					signedIn[s.base] = true
				}
				showState(t, ctx, s.base, s.answered)
			}
			if s.waiting {
				// The fake model's "slow" scenario pauses 1.2 s per step; shoot once two lookups show.
				run(t, ctx, chromedp.SendKeys(chromedp.CSS("#question"), "slow: why fsync on every put?"), pressEnter(false),
					chromedp.WaitVisible(chromedp.CSS(".progress .step:nth-child(2)")))
			} else {
				eval[bool](t, ctx, `document.activeElement.blur(); window.scrollTo(0, 0); true`)
			}
			run(t, ctx, chromedp.Sleep(200*time.Millisecond))
			c, cancel := context.WithTimeout(ctx, 30*time.Second)
			png, err := chromedp.Run(c, chromedp.CaptureScreenshot())
			cancel()
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(artifacts, s.name+".png"), png, 0o644); err != nil {
				t.Fatal(err)
			}
			if s.waiting {
				run(t, ctx, chromedp.WaitVisible(chromedp.CSS(".answer"))) // let it finish before the next shot
			}
			// DM Sans is bundled for the Envato preset only.
			if !s.loginPage {
				loaded := eval[bool](t, ctx, `document.fonts.ready.then(() => document.fonts.check('16px "DM Sans"') && [...document.fonts].some(f => f.family.replace(/"/g, "") === "DM Sans" && f.status === "loaded"))`, chromedp.EvalAwaitPromise)
				requested := eval[bool](t, ctx, `performance.getEntriesByType("resource").some(e => e.name.endsWith(".woff2"))`)
				if envato := s.base == appEnvatoURL; loaded != envato || requested != envato {
					t.Errorf("%s: DM Sans loaded=%v requested=%v, want %v", s.name, loaded, requested, envato)
				}
			}
		}
		noProblems(t, probs, "console")
	})
}

// pressEnter sends Enter the way a real keyboard does: one keyDown that
// carries the text, so a keydown handler's preventDefault stops the newline.
// (chromedp.KeyEvent sends a separate "char" event, which inserts "\r" even
// when the page prevents the default.) shift adds the Shift modifier.
func pressEnter(shift bool) action {
	return chromedp.Func(func(ctx context.Context, _ *chromedp.Target) error {
		var mods int64
		if shift {
			mods = int64(chromedp.ModifierShift)
		}
		for _, typ := range []input.DispatchKeyEventType{input.DispatchKeyEventTypeKeyDown, input.DispatchKeyEventTypeKeyUp} {
			p := input.DispatchKeyEventParams{Type: typ, Key: "Enter", Code: "Enter", WindowsVirtualKeyCode: 13, NativeVirtualKeyCode: 13, Modifiers: mods}
			if typ == input.DispatchKeyEventTypeKeyDown {
				p.Text, p.UnmodifiedText = "\r", "\r"
			}
			if _, err := chromedp.Call(ctx, input.DispatchKeyEvent, p); err != nil {
				return err
			}
		}
		return nil
	})
}

// showState loads the signed-in page with either an empty thread or exactly
// one answered question.
func showState(t *testing.T, ctx context.Context, base string, answered bool) {
	t.Helper()
	run(t, ctx, chromedp.Navigate(base+"/"), chromedp.WaitVisible(chromedp.CSS("#composer")))
	if n := eval[int](t, ctx, `document.querySelectorAll(".msg-user").length`); n > 0 {
		run(t, ctx, chromedp.Click(chromedp.CSS("#new-chat")), chromedp.WaitVisible(chromedp.CSS("#empty")))
	}
	if answered {
		run(t, ctx, chromedp.Click(chromedp.CSS(".starter")), chromedp.WaitVisible(chromedp.CSS(".answer")))
	}
}

// axTree renders the accessibility tree as indented "role \"name\"" lines,
// skipping ignored nodes, inline text boxes, and unnamed generic containers.
func axTree(nodes []*accessibility.Node) string {
	byID := map[accessibility.NodeID]*accessibility.Node{}
	for _, n := range nodes {
		byID[n.NodeID] = n
	}
	var b strings.Builder
	var walk func(n *accessibility.Node, depth int)
	walk = func(n *accessibility.Node, depth int) {
		role, name := axValue(n.Role), axValue(n.Name)
		skip := n.Ignored || role == "none" || role == "InlineTextBox" ||
			((role == "generic" || role == "StaticText") && name == "")
		if !skip {
			fmt.Fprintf(&b, "%s%s", strings.Repeat("  ", depth), role)
			if name != "" {
				fmt.Fprintf(&b, " %q", name)
			}
			b.WriteString("\n")
			depth++
		}
		for _, id := range n.ChildIDs {
			if c, ok := byID[id]; ok {
				walk(c, depth)
			}
		}
	}
	var roots []*accessibility.Node
	for _, n := range nodes {
		if n.ParentID == "" {
			roots = append(roots, n)
		}
	}
	sort.Slice(roots, func(i, j int) bool { return roots[i].NodeID < roots[j].NodeID })
	for _, r := range roots {
		walk(r, 0)
	}
	return b.String()
}

func axValue(v *accessibility.Value) string {
	if v == nil || len(v.Value) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal([]byte(v.Value), &s) == nil {
		return s
	}
	return string(v.Value)
}

# 003 results

Checked on the VPS on 28 and 29 Nov 2026 with Go 1.27.4, `chromedp` v0.24.0, and `chromedp/headless-shell` 159.0.8154.34 (pinned by digest), using the `tiny-kv` fixture and the scripted fake model only.

## Tests

`gofmt -l .` and `go vet ./...` are clean (main module and `e2e/`). `go test -race ./...` passes.

Browser tests (`./e2e/run.sh`, isolated internal Docker network, no published ports), in this order:

| Step | Result |
| --- | --- |
| SSE event order (HTTP) | `start, step, step, step, answer` for a normal question; `start, error` for a provider error; a JSON 400 (not a stream) for an empty question; `conversation_reset: true` in `start` after a 95k-token turn |
| Assertions (browser) | login page shows no project data; starters render and send on click; live progress seen at 1, 2, 3 lookups before the answer; waiting state (phase label, placeholder lines, busy Send) appears and clears; decision and file citation chips, sources, "3 lookups", turns left; no raw Markdown; an error card with Try again; history after reload (failed questions not kept); Shift+Enter adds a line, Enter sends and leaves the box empty; tab order; visible focus |
| Console | no errors, warnings, exceptions, or CSP violations |
| axe-core 4.14.0 | 0 violations on the sign-in, empty, and answered pages |
| Accessibility tree | landmarks, `list "Conversation"`, "You asked:", `article "Answer"`, labelled question box and buttons, `list "Sources"` (`ax-tree.txt` is produced by each run) |
| Screenshots | laptop and phone, light and dark, Envato preset, waiting state; read by Claude; fixes made from them are in the PR #4 history |
| Fonts | DM Sans loads on Envato pages and is never requested by the neutral theme |
| Stability | three consecutive full runs green after fixing three test races (login code polling, Enter key events, sign-out redirect) |

Screenshots: [screenshots/skeleton](screenshots/skeleton/).

## Not done (deferred)

See [tasks.md](tasks.md): error-state screenshots, browser tests for the rate-limit countdown and turn-cap lock, SSE handler unit tests in `internal/server`, and one real-provider run through the UI.

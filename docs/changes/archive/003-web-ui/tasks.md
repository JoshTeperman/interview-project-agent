# 003 tasks

- [x] Archive `002-snapshot-llm`
- [x] Backend: SSE endpoint, history, new conversation, `UI_THEME`, server-rendered pages
- [x] UI skeleton: header, empty state with starters, thread, live lookups, answer card with citation chips and sources, composer, error and rate-limit states, phone layout, neutral light/dark and Envato themes
- [x] Dev server with fake model and mailer
- [x] Browser test harness (isolated network, chromedp, axe) and first passing run
- [x] Josh's feedback: needs a waiting state. Added: phase label ("Thinking about your question…", then "Looking through the snapshot…"), elapsed seconds after 3 s, placeholder lines in the answer card, a spinner on Send, a page-load placeholder, and spinners on the sign-in buttons
- [ ] Deferred: Error-state screenshots (rate limit, turn cap, timeout, refusal, conversation reset)
- [ ] Deferred: More tests: rate-limit countdown and turn-cap lock in the browser; SSE handler unit tests in `internal/server`
- [x] Bundle DM Sans (OFL, 36 KB) for the Envato preset; browser tests check it loads there and is never requested by the neutral theme
- [ ] Deferred: One real-provider run through the UI (billed, cents)
- [ ] Deferred: Specs (`docs/specs/ui.md`), README, results.md

Deferred items: Josh merged the skeleton on 29 Nov 2026 and asked to move to M4, prioritising core capabilities. They stay open as follow-ups.

# 003: Embedded web chat UI (M3)

> Draft: skeleton for review. Decisions are marked for review until Josh confirms them.

## What

- The signed-in chat page and a restyled login page: plain HTML, CSS, and vanilla JavaScript embedded with `//go:embed` (S-D12, U3). No Node, no build step.
- `POST /api/chat/stream`: answers as Server-Sent Events, showing each lookup while the model works. `GET /api/chat/history` and `POST /api/chat/new` for reloads and fresh conversations.
- Clickable starter questions from `project.json` that send immediately (R11), citation chips for files and decision IDs, and a sources list on every answer (R6).
- Themes through CSS custom properties: a neutral default (light and dark) and an optional Envato-inspired preset, chosen per deployment with `UI_THEME` (U4).
- A dev-only server (`cmd/devserver`) with a scripted fake model, and browser tests (`e2e/`) in headless Chromium.

## Why

Interviewers need a clean, fast way to ask questions and see where answers came from, on a laptop or a phone (U1, U2). Nothing about the project may show before sign-in (R1, R14).

Requirements: U1, U2, U3, U4, R1, R6 (display), R11, R12, R14, S-D12.

## Decisions

| ID | Decision | Rationale | Decided by |
| --- | --- | --- | --- |
| 003-D1 | The browser posts the question with `fetch` and reads `text/event-stream` from the response body (EventSource only supports GET). Events: `start`, then a `step` per lookup, then `answer` or `error`. Rejections before a question is accepted (validation, rate limit, busy, turn cap) stay plain JSON errors. A comment line every 15 seconds keeps proxies from closing the stream. The answer text arrives whole: both providers are called without token streaming, so the stream shows progress, not words. | POST keeps the JSON-only CSRF defence. Token streaming would mean streaming in both hand-written clients; the progress events already show the app is working. | Claude (for review) |
| 003-D2 | Model output is rendered as DOM nodes built with `textContent`, never `innerHTML`: a small Markdown subset (paragraphs, lists, headings, quotes, code, bold, italics). Code spans that look like snapshot paths, and decision IDs such as `KV-D2`, become citation chips. Links are shown as plain text. | Model output is untrusted (it can echo snapshot text). The subset covers what the prompt asks for. | Claude (for review) |
| 003-D3 | Each session keeps its answered questions in memory, so a reload shows the thread again. "New conversation" clears the conversation and the history; it doesn't give turns back. Failed questions aren't kept. | Reloads are common on phones. Clearing without a refund keeps the turn cap a hard spend bound. | Claude (for review) |
| 003-D4 | `UI_THEME` (`neutral` or `envato`) is rendered into `<html data-theme>` by the server, so the page never flashes the wrong theme. Neutral follows the system light or dark setting; the Envato preset is light only, as specified. The Envato preset uses DM Sans, bundled as one 36 KB variable `woff2` (Latin, upright, all weights) from `@fontsource-variable/dm-sans` 5.3.0, checksum-verified, SIL OFL 1.1 with its license in `web/static/fonts/`. It is served from the app itself (no outside font service, CSP unchanged), and only pages with the Envato preset download it. | Server rendering avoids a theme flash. Josh chose to bundle DM Sans (28 Nov 2026); 36 KB was the smallest file that covers every weight. | Claude (theme rendering, for review); Josh (DM Sans) |
| 003-D5 | `cmd/devserver` runs the same app with a fake mailer (codes in the log, plus a `/__dev/code` route) and a scripted fake model whose keywords trigger each error state. It isn't in the production image (the Dockerfile builds only `cmd/server`). | Deterministic, free UI work and browser tests, without touching production code paths. | Claude (for review) |
| 003-D6 | Browser tests use `chromedp` v0.24.0 in a separate Go module (`e2e/`) against `chromedp/headless-shell` 159.0.8154.34 pinned by digest. App, browser, and runner run on an internal Docker network with an isolated gateway and no published ports; the browser is capped at 1 GB, 1 CPU, 512 MB shm; runs are serialised with `flock` and torn down with `down -v --remove-orphans`. The dev server serves HTTPS with a throwaway self-signed certificate so the `__Host-` Secure cookie works exactly as in production. `axe-core` 4.14.0 is vendored (checksum-verified) for accessibility checks. | Approved by Josh (chromedp, no Node, isolation rules). HTTPS was needed because Chromium won't store Secure cookies from plain HTTP on a non-localhost host. The alternative, letting the browser share the app's network stack so it can use `http://localhost`, was rejected: it merges the two services and relies on a localhost exception production never uses; service names avoid `app` and `dev`, whose whole TLDs are HSTS-preloaded. | Josh (harness rules; kept HTTPS over a shared network stack with plain `http://localhost`, 29 Nov 2026), Claude (details) |

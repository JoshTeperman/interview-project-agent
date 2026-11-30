# Web UI

Plain HTML, CSS, and vanilla JavaScript in `web/`, embedded with `//go:embed` (S-D12). No build step.

## Pages

- `GET /login` (public): email, then a 6-digit code. Shows nothing about the project.
- `GET /` (signed in): header (project name, questions left, New conversation, Sign out), an empty state with the snapshot's starter questions, the thread, and a question box fixed to the bottom. A starter click sends immediately. Enter sends; Shift+Enter adds a line.

`UI_THEME` (`neutral` or `envato`) is rendered into `<html data-theme>`. Neutral follows the system light or dark setting. Envato is light only and uses the bundled DM Sans (`web/static/fonts/`, SIL OFL 1.1), which only that theme downloads.

## Chat API used by the page

- `POST /api/chat/stream` `{"message"}`: rejections (400, 403, 409, 415, 429) are JSON errors. Once accepted, `text/event-stream` with events `start {conversation_reset}`, `step {tool, target, error?}` per lookup, then `answer` (same body as `POST /api/chat`) or `error {error, message}`. A `: ping` comment every 15 seconds.
- `GET /api/chat/history`: `{exchanges: [{question, answer, sources, steps, cap_hit, truncated, conversation_reset}], turns_remaining}`. Answered questions only.
- `POST /api/chat/new`: drops the conversation and history. Turns aren't refunded.
- `GET /api/starters`, `GET /api/me`, `POST /api/auth/logout`.

## States (U2)

- **Waiting:** the answer card shows a spinner and a phase ("Thinking about your question…", then "Looking through the snapshot…" with each lookup), elapsed seconds after 3 s, and placeholder lines. Send shows a spinner and is disabled. The page shows placeholders while it loads; sign-in buttons show a spinner.
- **Answer:** a Markdown subset rendered as DOM nodes (never `innerHTML`). Snapshot paths in code spans and decision IDs (`KV-D2`) become citation chips; a Sources list and a collapsible "N lookups" follow. Notes for a lookup-capped or length-capped answer.
- **Errors:** provider error and timeout show in the card with Try again; refusal and conversation-full show in the card; rate limit shows a countdown banner and disables Send; the turn cap locks the question box; busy, empty, or too-long questions show a banner. A 401 returns to `/login`.
- **Conversation reset:** a divider in the thread when the context limit starts a fresh conversation.

## Accessibility

Skip link, landmarks, labelled controls, `role="status"` progress (the elapsed counter is hidden from screen readers), "You asked:" before each question, answer cards named "Answer", visible focus, and reduced-motion support.

## Dev server and browser tests

`go run ./cmd/devserver` serves the app on `127.0.0.1:8090` with the fixture and a scripted fake model; login codes go to the log. Never deploy it. `./e2e/run.sh` runs the browser tests; see `e2e/compose.yaml` for the isolation.

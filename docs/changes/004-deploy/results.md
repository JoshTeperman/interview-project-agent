# 004 results

## Unit tests

`go test -race ./...` passes. New: `internal/egress` (allowlist parsing and matching, including suffix tricks; public-address classification across private, CGNAT/tailnet, metadata, ULA, and IPv4-mapped forms; a working tunnel; refusals for non-allowlisted hosts, wrong ports, raw addresses, names resolving to loopback or metadata, and names mixing public and private answers; plain HTTP refused) and `internal/mail` (SMTP through the proxy works; a proxy without the SMTP host refuses it and the error has no password).

## Dry run on the VPS (29 Nov 2026, no Tailscale login, placeholder `.env`)

The stack ran with the fixture snapshot and placeholder credentials. Without an auth key Tailscale only waited for a login, so no node was created and nothing was published. `./deploy/verify.sh`:

| Check | Result |
| --- | --- |
| The app answers on `127.0.0.1:8080` inside its network stack (after restarting Tailscale) | PASS |
| Direct HTTPS from the app's stack has no route | PASS |
| The proxy refuses `example.com:443` and `100.100.100.100` (also in the proxy log as `egress_denied`) | PASS |
| The proxy allows `api.anthropic.com:443`, `api.openai.com:443`, and `smtp.gmail.com:587` (SMTP `220` greeting) | PASS |
| From the egress bridge: port 80 dropped; the host (bridge gateway) and the host's tailnet address unreachable | PASS |
| From the egress bridge: HTTPS to the internet passes (the proxy is the strict layer) | PASS |

Tailscale reached `controlplane.tailscale.com` through the proxy. Idle memory: app 1.8 MB, egress 2.5 MB, Tailscale 16 MB. nginx on `127.0.0.1:8080`, the host's tailnet-only `tailscale serve`, and the rest of `DOCKER-USER` were unchanged. `./deploy/down.sh --purge` left no containers, networks, volumes, bridge, or firewall rules.

## Not yet verified

The live deployment: Funnel reachability, the Funnel certificate, `X-Forwarded-For`, a real Gmail send, and both LLM providers through the proxy.

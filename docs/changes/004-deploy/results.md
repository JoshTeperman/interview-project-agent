# 004 results

## Unit tests

`go test -race ./...` passes. `internal/mail` tests SMTP through a CONNECT proxy, and that a refusing proxy gives an error without the password. (The first version had its own proxy with unit tests; it was replaced by Smokescreen after review.)

## Dry run with Smokescreen (30 Nov 2026, no Tailscale login, placeholder `.env`)

Smokescreen v1.0.1 replaced the hand-written proxy. `./deploy/verify.sh`, 13 of 13 checks pass:

| Check | Result |
| --- | --- |
| The app answers on `127.0.0.1:8080` inside its network stack | PASS |
| Direct HTTPS from the app's stack has no route | PASS |
| Smokescreen refuses `example.com:443` and `100.100.100.100:443` (logged as `allow: false`) | PASS |
| Smokescreen allows `api.anthropic.com:443`, `api.openai.com:443`, a DERP relay (`derp1.tailscale.com:443`), and `smtp.gmail.com:587` (SMTP `220` greeting) | PASS |
| `api.openai.com:80` is blocked: Smokescreen allows the host (it matches names, not ports) and the host firewall drops the dial (`Timed out connecting to remote host`) | PASS |
| From the egress bridge: port 80 dropped; the host and its tailnet address unreachable; HTTPS to the internet passes | PASS |

Tailscale reached its control plane through Smokescreen. Idle memory: app 1.8 MB, Smokescreen 5.5 MB, pause 1 MB, Tailscale 16 MB. `./deploy/down.sh --purge` again left nothing behind.

## Firewall unit (30 Nov 2026)

`./deploy/firewall.sh install`: `ipa-egress-firewall.service` enabled and active, ordered before `docker.service`, wanted (not required) by it. After the rules were removed by hand, restarting the unit put them back. A second install left no stale links. `uninstall` removed the unit, the `/usr/local/sbin` copy, and the rules; Docker kept no reference to it. A real reboot wasn't tested (restarting Docker would restart every container on the VPS). The unit is left uninstalled until go-live.

## First dry run, with the hand-written proxy (29 Nov 2026)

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

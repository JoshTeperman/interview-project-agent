# 004 tasks

- [x] Close out M3 (archived with results; follow-ups deferred)
- [x] Egress proxy with tests; proxy support in the LLM clients and the SMTP sender
- [x] Review (PR #5): replace the hand-written proxy with Smokescreen; `verify.sh` passes (13 checks, now including a DERP relay and the port limit); `internal/egress` and `cmd/egressproxy` removed
- [x] Production Compose stack: pause, egress, Tailscale (userspace, Funnel), app; no published ports
- [x] `deploy/firewall.sh`, `up.sh`, `down.sh`, `verify.sh`
- [x] Dry run on the VPS without a Tailscale login: verify passes; teardown leaves nothing behind
- [ ] Josh: tailnet policy (tag owner, `funnel` node attribute), a tagged auth key, `.env` values, the snapshot, go-ahead
- [ ] Go live; confirm `X-Forwarded-For` from Funnel; run `verify.sh` against the live stack
- [ ] Verification checklist (Master Chief): Gmail deliverability, switching OpenAI and Anthropic, tailnet isolation, R8
- [x] Persist the firewall across reboots: `ipa-egress-firewall.service` (installed by `up.sh`; tested install, restore after a manual flush, reinstall, and clean uninstall)

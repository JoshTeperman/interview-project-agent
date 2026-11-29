# 004 tasks

- [x] Close out M3 (archived with results; follow-ups deferred)
- [x] Egress proxy (`internal/egress`, `cmd/egressproxy`) with tests; proxy support in the LLM clients and the SMTP sender
- [x] Production Compose stack: pause, egress, Tailscale (userspace, Funnel), app; no published ports
- [x] `deploy/firewall.sh`, `up.sh`, `down.sh`, `verify.sh`
- [x] Dry run on the VPS without a Tailscale login: verify passes; teardown leaves nothing behind
- [ ] Josh: tailnet policy (tag owner, `funnel` node attribute), a tagged auth key, `.env` values, the snapshot, go-ahead
- [ ] Go live; confirm `X-Forwarded-For` from Funnel; run `verify.sh` against the live stack
- [ ] Verification checklist (Master Chief): Gmail deliverability, switching OpenAI and Anthropic, tailnet isolation, R8
- [ ] Decide: persist the firewall across reboots (systemd unit)

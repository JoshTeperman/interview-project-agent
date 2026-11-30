# 004: Isolated Tailscale Funnel deployment (M4)

## What

- A production Compose stack: a pause container that owns one network stack, the app and a Tailscale sidecar sharing it, and an egress proxy. No published ports. Funnel serves port 443 on the sidecar's own node to the app on `127.0.0.1:8080`.
- Smokescreen (Stripe's CONNECT proxy, v1.0.1, pinned image) as the only route out: a hostname allowlist (`deploy/smokescreen-acl.yaml.tmpl`) and refusal of internal addresses.
- `EGRESS_PROXY` support in the LLM clients and the SMTP sender.
- `deploy/firewall.sh` (host rules for the egress bridge), `deploy/up.sh`, `deploy/down.sh` (stop, or `--purge`), `deploy/verify.sh` (egress checks).

## Why

The URL is public, and the model reads untrusted snapshot text, so a prompt injection must not be able to reach the host, the tailnet (`gh-token-service`, nginx), or arbitrary internet hosts (R9). The VPS's existing tailnet hostname, its port 443, and the nginx routes behind it must stay untouched (R8), and the endpoint must come down with one command (R13).

Requirements: R8, R9, R10, R13, S-D5, S-D10.

## Decisions

| ID | Decision | Rationale | Decided by |
| --- | --- | --- | --- |
| 004-D1 | Outbound traffic is a strict allowlist. The app and Tailscale sit on an `internal` Docker network with no route out; their only way out is Smokescreen (`ghcr.io/stripe/smokescreen` v1.0.1, pinned by digest) on the egress bridge. Its ACL allows `api.openai.com`, `api.anthropic.com`, `${SMTP_HOST}`, `*.tailscale.com` (control plane and DERP relays), and `acme-v02.api.letsencrypt.org`, and nothing else; client-chosen upstream proxies are refused. It refuses private, loopback, link-local and metadata, CGNAT (the tailnet), ULA, NAT64, 6to4 and Teredo addresses by default, and the config repeats the key ranges. Smokescreen matches host names only, not ports, so the host firewall (004-D2) is what limits traffic to 443 and `SMTP_PORT`: `verify.sh` shows Smokescreen allowing `api.openai.com:80` and the firewall dropping the dial. | Josh: no egress beyond what is strictly allowlisted. A hand-written proxy was replaced at Josh and Master Chief's request (PR #5 review): maintained, widely used code instead of ~280 lines of our own security-critical code. Smokescreen v1 is Stripe's stable line; v1.0.1 is the only published image. | Josh and Master Chief (Smokescreen), Claude (configuration) |
| 004-D2 | A host firewall on the egress bridge (`br-ipa-egress`, fixed subnet `172.31.250.0/24`) is a second layer: forwarded traffic only to public addresses on TCP 443 or `SMTP_PORT`, and nothing from the bridge into the host. It persists across reboots as a systemd unit, `ipa-egress-firewall.service`, which runs a copy of the script from `/usr/local/sbin` before `docker.service`, so the rules exist before Docker restarts the containers. Docker *wants* the unit but doesn't *require* it: if the unit ever failed, Docker and the host's other containers would still start, with Smokescreen's checks still in force. `up.sh` installs or refreshes it; `down.sh --purge` uninstalls it. | Defence in depth, and the only port limit, since Smokescreen allows any port on an allowed host. Running before Docker leaves no window after a reboot. | Josh (persist with systemd), Claude (unit design) |
| 004-D3 | The Tailscale sidecar (`tailscale/tailscale` v1.104.7, pinned by digest) runs in userspace mode with all capabilities dropped, logs and support data off, DNS not accepted, as a tagged node (`tag:interview-agent` by default). Its traffic goes through the egress proxy, so it uses DERP relays over HTTPS instead of direct UDP. The auth key is read from the shell on the first `up.sh` only and never written to disk; the node identity lives in the `tailscale-state` volume. | Userspace mode means no tun device, so nothing in the stack can route into the tailnet. DERP-only adds a little latency, which doesn't matter for a chat. | Claude (for review) |
| 004-D4 | A `registry.k8s.io/pause:3.10` container (pinned) owns the shared network stack. | In the dry run, Tailscale restarting left the app in a dead network stack while it shared Tailscale's directly. With a pause owner, either can restart. | Claude (for review) |
| 004-D5 | `TRUST_FORWARDED_FOR=true` in production: only Tailscale Serve can reach `127.0.0.1:8080`, and it adds `X-Forwarded-For`. | Per-IP limits need the visitor's address (001-D5 left this to M4). To confirm on the live Funnel. | Claude (for review) |
| 004-D6 | Memory caps: app 256 MB, Tailscale 128 MB, egress 64 MB, pause 16 MB; read-only root filesystems, `no-new-privileges`, PID limits. The dev server's default port moved to 8090 because nginx owns `127.0.0.1:8080` on the VPS. | Fits the 4 GB VPS with room to spare (measured use is well under 25 MB in total at idle). | Claude (for review) |

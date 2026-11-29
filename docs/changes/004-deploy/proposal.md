# 004: Isolated Tailscale Funnel deployment (M4)

## What

- A production Compose stack: a pause container that owns one network stack, the app and a Tailscale sidecar sharing it, and an egress proxy. No published ports. Funnel serves port 443 on the sidecar's own node to the app on `127.0.0.1:8080`.
- `cmd/egressproxy` (`internal/egress`): the only route out, a CONNECT proxy with a `host:port` allowlist that refuses anything resolving to a non-public address.
- `EGRESS_PROXY` support in the LLM clients and the SMTP sender.
- `deploy/firewall.sh` (host rules for the egress bridge), `deploy/up.sh`, `deploy/down.sh` (stop, or `--purge`), `deploy/verify.sh` (egress checks).

## Why

The URL is public, and the model reads untrusted snapshot text, so a prompt injection must not be able to reach the host, the tailnet (`gh-token-service`, nginx), or arbitrary internet hosts (R9). The VPS's existing tailnet hostname, its port 443, and the nginx routes behind it must stay untouched (R8), and the endpoint must come down with one command (R13).

Requirements: R8, R9, R10, R13, S-D5, S-D10.

## Decisions

| ID | Decision | Rationale | Decided by |
| --- | --- | --- | --- |
| 004-D1 | Outbound traffic is a strict allowlist: the app and Tailscale sit on an `internal` Docker network with no route out, and their only way out is the egress proxy, which accepts CONNECT to `api.openai.com:443`, `api.anthropic.com:443`, `${SMTP_HOST}:${SMTP_PORT}`, `*.tailscale.com:443`, and `acme-v02.api.letsencrypt.org:443` only. It resolves names itself, refuses any name with a non-public answer (loopback, private, `100.64.0.0/10`, link-local, metadata, ULA), and dials the address it checked. | Josh: no egress beyond what is strictly allowlisted. Port-only rules would let an injected prompt reach any HTTPS host. | Josh (strict allowlist), Claude (proxy design) |
| 004-D2 | A host firewall on the egress bridge (`br-ipa-egress`, fixed subnet `172.31.250.0/24`) is a second layer: forwarded traffic only to public addresses on TCP 443 or 587, and nothing from the bridge into the host. `up.sh` applies it; `down.sh --purge` removes it. It is not persisted across reboots: after a reboot the containers restart on their own, and only the proxy's checks apply until `up.sh` runs again. | Defence in depth if the proxy had a bug. Persisting it needs a systemd unit on the host, left for Josh to decide. | Claude (for review) |
| 004-D3 | The Tailscale sidecar (`tailscale/tailscale` v1.104.7, pinned by digest) runs in userspace mode with all capabilities dropped, logs and support data off, DNS not accepted, as a tagged node (`tag:interview-agent` by default). Its traffic goes through the egress proxy, so it uses DERP relays over HTTPS instead of direct UDP. The auth key is read from the shell on the first `up.sh` only and never written to disk; the node identity lives in the `tailscale-state` volume. | Userspace mode means no tun device, so nothing in the stack can route into the tailnet. DERP-only adds a little latency, which doesn't matter for a chat. | Claude (for review) |
| 004-D4 | A `registry.k8s.io/pause:3.10` container (pinned) owns the shared network stack. | In the dry run, Tailscale restarting left the app in a dead network stack while it shared Tailscale's directly. With a pause owner, either can restart. | Claude (for review) |
| 004-D5 | `TRUST_FORWARDED_FOR=true` in production: only Tailscale Serve can reach `127.0.0.1:8080`, and it adds `X-Forwarded-For`. | Per-IP limits need the visitor's address (001-D5 left this to M4). To confirm on the live Funnel. | Claude (for review) |
| 004-D6 | Memory caps: app 256 MB, Tailscale 128 MB, egress 64 MB, pause 16 MB; read-only root filesystems, `no-new-privileges`, PID limits. The dev server's default port moved to 8090 because nginx owns `127.0.0.1:8080` on the VPS. | Fits the 4 GB VPS with room to spare (measured use is well under 25 MB in total at idle). | Claude (for review) |

# Deployment

The production stack is `compose.yaml`, run with the scripts in `deploy/`. Nothing publishes a port on the host.

| Service | Image | Networks | Job |
| --- | --- | --- | --- |
| `netns` | `registry.k8s.io/pause:3.10` (pinned) | `internal` | Owns the network stack that `tailscale` and `app` share |
| `tailscale` | `tailscale/tailscale` v1.104.7 (pinned) | via `netns` | Its own node (`TS_HOSTNAME`, tag `TS_TAG`); Funnel on 443 → `http://127.0.0.1:8080` (`deploy/serve.json`); userspace mode; traffic through `egress` |
| `app` | this repo (`/server`) | via `netns` | Listens on `127.0.0.1:8080`; snapshot mounted read-only; `DATA_DIR` for the question log |
| `egress` | this repo (`/egressproxy`) | `internal`, `egress` (`br-ipa-egress`, `172.31.250.0/24`) | The only way out: CONNECT to `EGRESS_ALLOW` host:port pairs on public addresses |

`internal` is a Docker `internal` network: no route to the host or the internet.

## Egress

`EGRESS_ALLOW` (set in `compose.yaml`): `api.openai.com:443`, `api.anthropic.com:443`, `${SMTP_HOST}:${SMTP_PORT}`, `*.tailscale.com:443`, `acme-v02.api.letsencrypt.org:443`. The proxy refuses other destinations, raw addresses, and names with any non-public answer, and logs `egress_open`, `egress_close`, and `egress_denied`.

`deploy/firewall.sh` adds the host layer for `br-ipa-egress`: `INPUT` drops everything from the bridge; a `DOCKER-USER` jump to `IPA-EGRESS` drops the tailnet and private ranges and allows only TCP 443 and 587. Rules aren't persisted across reboots; run `./deploy/up.sh` after a reboot.

## Commands

```sh
TS_AUTHKEY=tskey-auth-... ./deploy/up.sh   # first run; the key is never written to disk
./deploy/up.sh                             # later runs and updates
./deploy/verify.sh                         # egress checks, PASS/FAIL per check
./deploy/down.sh                           # take the app offline (keeps the Tailscale identity)
./deploy/down.sh --purge                   # also log out, delete state, remove firewall rules
```

## Tailnet prerequisites

In the tailnet policy: an owner for the tag (`"tagOwners": {"tag:interview-agent": ["autogroup:admin"]}`) and Funnel for it (`"nodeAttrs": [{"target": ["tag:interview-agent"], "attr": ["funnel"]}]`). HTTPS certificates must be enabled for the tailnet. The auth key should be tagged, pre-approved, single-use, and not ephemeral.

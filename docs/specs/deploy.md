# Deployment

The production stack is `compose.yaml`, run with the scripts in `deploy/`. Nothing publishes a port on the host.

| Service | Image | Networks | Job |
| --- | --- | --- | --- |
| `netns` | `registry.k8s.io/pause:3.10` (pinned) | `internal` | Owns the network stack that `tailscale` and `app` share |
| `tailscale` | `tailscale/tailscale` v1.104.7 (pinned) | via `netns` | Its own node (`TS_HOSTNAME`, tag `TS_TAG`); Funnel on 443 → `http://127.0.0.1:8080` (`deploy/serve.json`); userspace mode; traffic through `egress` |
| `app` | this repo (`/server`) | via `netns` | Listens on `127.0.0.1:8080`; snapshot mounted read-only; `DATA_DIR` for the question log |
| `egress` | `ghcr.io/stripe/smokescreen` v1.0.1 (pinned) | `internal`, `egress` (`br-ipa-egress`, `172.31.250.0/24`) | The only way out: CONNECT to allowlisted hosts on public addresses |

`internal` is a Docker `internal` network: no route to the host or the internet.

## Egress

Smokescreen (`deploy/smokescreen.yaml`) listens on port 3128. Its ACL (`deploy/smokescreen-acl.yaml.tmpl`, rendered by `up.sh` into `deploy/generated/` with `SMTP_HOST` filled in) allows `api.openai.com`, `api.anthropic.com`, `${SMTP_HOST}`, `*.tailscale.com`, and `acme-v02.api.letsencrypt.org`. Clients have no certificates, so every request uses the default rule (`allow_missing_role`). It refuses other hosts, client-chosen upstream proxies, and internal addresses, and logs every decision (`CANONICAL-PROXY-DECISION`).

Smokescreen matches host names, not ports; the host firewall limits ports.

`deploy/firewall.sh` adds the host layer for `br-ipa-egress`: `INPUT` drops everything from the bridge; a `DOCKER-USER` jump to `IPA-EGRESS` drops the tailnet and private ranges and allows only TCP 443 and `SMTP_PORT` (default 587). `./deploy/firewall.sh install` (run by `up.sh`) also installs `ipa-egress-firewall.service`: a copy of the script in `/usr/local/sbin`, run at boot before `docker.service` (wanted by Docker, not required, so a failure can't stop Docker). `./deploy/firewall.sh uninstall` (run by `down.sh --purge`) removes the unit, the copy, and the rules.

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

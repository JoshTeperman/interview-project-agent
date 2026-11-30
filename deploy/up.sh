#!/bin/sh
# Starts (or updates) the production stack: build, host firewall, containers.
#
#   TS_AUTHKEY=tskey-auth-... ./deploy/up.sh   first run: logs the Tailscale node in
#   ./deploy/up.sh                              later runs: the node identity is kept
#
# The auth key is read from the environment and never written to disk; after
# the first login the node's state lives in the tailscale-state volume.
set -eu
cd "$(dirname "$0")/.."
[ -f .env ] || { echo ".env is missing (copy .env.example and fill it in)" >&2; exit 1; }
set -a; . ./.env; set +a
: "${TS_HOSTNAME:?set TS_HOSTNAME in .env}"
: "${SNAPSHOT_HOST_DIR:?set SNAPSHOT_HOST_DIR in .env}"
[ -d "$SNAPSHOT_HOST_DIR" ] || { echo "SNAPSHOT_HOST_DIR is not a directory" >&2; exit 1; }
mkdir -p "${DATA_HOST_DIR:-./data}" && chown 65532:65532 "${DATA_HOST_DIR:-./data}"

if ! docker volume inspect interview-project-agent_tailscale-state >/dev/null 2>&1 && [ -z "${TS_AUTHKEY:-}" ]; then
  echo "first run: set TS_AUTHKEY (a tagged, pre-approved Tailscale auth key) in the environment" >&2
  exit 1
fi

# Fill the SMTP host into the egress allowlist.
SMTP_HOST=${SMTP_HOST:-smtp.gmail.com}
case "$SMTP_HOST" in *[!A-Za-z0-9.-]*|"") echo "SMTP_HOST must be a plain host name" >&2; exit 1 ;; esac
mkdir -p deploy/generated
sed "s/\${SMTP_HOST}/$SMTP_HOST/" deploy/smokescreen-acl.yaml.tmpl > deploy/generated/smokescreen-acl.yaml
chmod 0644 deploy/generated/smokescreen-acl.yaml

docker compose build
docker compose up -d --remove-orphans egress   # creates the networks, including br-ipa-egress
./deploy/firewall.sh install   # applies now and on every boot
docker compose up -d --remove-orphans
echo "started; check with: docker compose ps && docker compose logs -f tailscale"

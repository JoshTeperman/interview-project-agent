#!/bin/sh
# Takes the app off the internet (R13).
#
#   ./deploy/down.sh          stop everything; the Tailscale identity is kept, so ./deploy/up.sh brings it back
#   ./deploy/down.sh --purge  also log the node out, delete its identity, and remove the firewall unit and rules
set -eu
cd "$(dirname "$0")/.."
if [ "${1:-}" = --purge ]; then
  docker compose exec -T tailscale tailscale logout 2>/dev/null || true
  docker compose down -v --remove-orphans
  ./deploy/firewall.sh uninstall
  echo "stopped and purged; remove the machine from the Tailscale admin console if it is still listed"
else
  docker compose down --remove-orphans
  echo "stopped; the Funnel URL no longer answers"
fi

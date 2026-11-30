#!/bin/sh
# Host firewall for the egress bridge (M4, R9), a second layer under the egress
# proxy's own checks. Idempotent; run as root. Touches nothing but its own chain
# and two jump rules, all keyed to the bridge br-ipa-egress:
#
#   - traffic from the bridge to the host itself is dropped (INPUT), so nothing
#     on that network can reach host services (nginx, tailscaled, gh-token-service);
#   - forwarded traffic from the bridge may only go to public addresses on
#     TCP 443 or SMTP_PORT (default 587); the tailnet (100.64.0.0/10), private,
#     loopback, link-local and multicast ranges are dropped. Smokescreen's
#     allowlist is by host name only, so this layer is what limits ports.
#
#   ./deploy/firewall.sh          apply
#   ./deploy/firewall.sh remove   remove the chain and the jumps
set -eu
IF=br-ipa-egress
CHAIN=IPA-EGRESS

remove() {
  while iptables -C DOCKER-USER -i "$IF" -j "$CHAIN" 2>/dev/null; do iptables -D DOCKER-USER -i "$IF" -j "$CHAIN"; done
  while iptables -C INPUT -i "$IF" -j DROP 2>/dev/null; do iptables -D INPUT -i "$IF" -j DROP; done
  iptables -F "$CHAIN" 2>/dev/null || true
  iptables -X "$CHAIN" 2>/dev/null || true
}

if [ "${1:-}" = remove ]; then
  remove
  echo "egress firewall removed"
  exit 0
fi

iptables -N "$CHAIN" 2>/dev/null || iptables -F "$CHAIN"
iptables -A "$CHAIN" -m conntrack --ctstate ESTABLISHED,RELATED -j RETURN
for net in 0.0.0.0/8 10.0.0.0/8 100.64.0.0/10 127.0.0.0/8 169.254.0.0/16 172.16.0.0/12 192.168.0.0/16 224.0.0.0/3; do
  iptables -A "$CHAIN" -d "$net" -j DROP
done
SMTP_PORT=${SMTP_PORT:-587}
case "$SMTP_PORT" in *[!0-9]*|"") echo "SMTP_PORT must be a number" >&2; exit 1 ;; esac
iptables -A "$CHAIN" -p tcp -m multiport --dports "443,$SMTP_PORT" -j RETURN
iptables -A "$CHAIN" -j DROP

iptables -C DOCKER-USER -i "$IF" -j "$CHAIN" 2>/dev/null || iptables -I DOCKER-USER 1 -i "$IF" -j "$CHAIN"
iptables -C INPUT -i "$IF" -j DROP 2>/dev/null || iptables -I INPUT 1 -i "$IF" -j DROP
echo "egress firewall applied to $IF"

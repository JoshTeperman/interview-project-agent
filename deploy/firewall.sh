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
#   ./deploy/firewall.sh            apply now
#   ./deploy/firewall.sh install    apply now and on every boot (systemd unit, 004-D2)
#   ./deploy/firewall.sh uninstall  remove the unit and the rules
#   ./deploy/firewall.sh remove     remove the rules only
#
# The unit runs a copy of this script from /usr/local/sbin before docker.service
# starts, so the rules exist before Docker restarts the containers after a reboot.
set -eu
UNIT=ipa-egress-firewall.service
BIN=/usr/local/sbin/ipa-egress-firewall
IF=br-ipa-egress
CHAIN=IPA-EGRESS

remove() {
  while iptables -C DOCKER-USER -i "$IF" -j "$CHAIN" 2>/dev/null; do iptables -D DOCKER-USER -i "$IF" -j "$CHAIN"; done
  while iptables -C INPUT -i "$IF" -j DROP 2>/dev/null; do iptables -D INPUT -i "$IF" -j DROP; done
  iptables -F "$CHAIN" 2>/dev/null || true
  iptables -X "$CHAIN" 2>/dev/null || true
}

case "${1:-apply}" in
  apply) ;;
  remove)
    remove
    echo "egress firewall removed"
    exit 0 ;;
  install)
    SMTP_PORT=${SMTP_PORT:-587}
    case "$SMTP_PORT" in *[!0-9]*|"") echo "SMTP_PORT must be a number" >&2; exit 1 ;; esac
    install -m 0755 "$0" "$BIN"
    cat > /etc/systemd/system/$UNIT <<UNIT_EOF
[Unit]
Description=Egress firewall for interview-project-agent (br-ipa-egress)
# Before Docker, so the rules exist before containers restart after a reboot.
Before=docker.service
Wants=network-pre.target
After=network-pre.target

[Service]
Type=oneshot
RemainAfterExit=yes
Environment=SMTP_PORT=$SMTP_PORT
ExecStart=$BIN apply
ExecStop=$BIN remove

[Install]
# Wanted, not required, by Docker: if this unit fails, Docker (and every other
# container on the host) still starts; Smokescreen's checks still apply.
WantedBy=multi-user.target docker.service
UNIT_EOF
    systemctl daemon-reload
    systemctl reenable "$UNIT" >/dev/null 2>&1 # drops links from an earlier install
    systemctl restart "$UNIT"
    echo "egress firewall installed as $UNIT (SMTP_PORT=$SMTP_PORT)"
    exit 0 ;;
  uninstall)
    systemctl disable --now "$UNIT" >/dev/null 2>&1 || true
    rm -f /etc/systemd/system/$UNIT "$BIN"
    systemctl daemon-reload
    remove
    echo "egress firewall unit and rules removed"
    exit 0 ;;
  *) echo "usage: $0 [apply|install|uninstall|remove]" >&2; exit 2 ;;
esac

# Docker creates DOCKER-USER when it starts; create it first if this runs before Docker.
iptables -N DOCKER-USER 2>/dev/null || true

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

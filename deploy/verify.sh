#!/bin/sh
# Checks the egress isolation of the running stack (M4, R9). Run after ./deploy/up.sh.
# Prints PASS or FAIL per check and exits non-zero if any check fails.
#
# Layer 1, from the app's own network stack: no direct route anywhere; the
# egress proxy allows only allowlisted host:port pairs.
# Layer 2, from the egress bridge: the host firewall drops traffic to the host,
# the tailnet, private ranges, and any port but 443 and 587.
set -u
cd "$(dirname "$0")/.."
CURL=curlimages/curl@sha256:3fb7e13e5d179a845c97d78204f3f1064d1907037f26a3ebf91710571151fd93 # 8.23.0
TS=$(docker compose ps -q netns) # the shared network stack of the app and Tailscale
[ -n "$TS" ] || { echo "the stack isn't running" >&2; exit 1; }
SMTP_HOST=$(sed -n 's/^SMTP_HOST=//p' .env | tail -1); SMTP_HOST=${SMTP_HOST:-smtp.gmail.com}
HOST_TS_IP=$(tailscale ip -4 2>/dev/null | head -1)
fails=0

in_app() { docker run --rm --network "container:$TS" "$CURL" "$@"; }
on_bridge() { docker run --rm --network interview-project-agent_egress "$CURL" "$@"; }
check() { # check <description> <expect: ok|blocked> <command...>
  desc=$1 expect=$2; shift 2
  if "$@" >/dev/null 2>&1; then got=ok; else got=blocked; fi
  if [ "$got" = "$expect" ]; then echo "PASS  $desc"; else echo "FAIL  $desc (got $got, want $expect)"; fails=$((fails + 1)); fi
}
# A CONNECT through the proxy that gets any HTTP answer from the far end counts as ok.
via_proxy() { in_app -sS -m 10 -o /dev/null -x http://egress:3128 "$@"; }

echo "Layer 1: app network stack"
check "the app answers on 127.0.0.1:8080 inside its stack"   ok      in_app -sS -m 5 -o /dev/null http://127.0.0.1:8080/healthz
check "direct HTTPS to example.com has no route"           blocked in_app -sS -m 5 -o /dev/null https://example.com
check "proxy refuses example.com:443"                       blocked via_proxy https://example.com
check "proxy refuses 100.100.100.100 (tailnet)"             blocked via_proxy https://100.100.100.100
check "proxy allows api.anthropic.com:443"                  ok      via_proxy https://api.anthropic.com/
check "proxy allows api.openai.com:443"                     ok      via_proxy https://api.openai.com/
check "proxy allows a Tailscale DERP relay (derp1.tailscale.com:443)" ok  via_proxy https://derp1.tailscale.com/
check "an allowed host on port 80 is blocked (the firewall limits ports)" blocked via_proxy -p http://api.openai.com:80/
check "proxy allows $SMTP_HOST:587 (SMTP greeting)"         ok      sh -c "docker run --rm --network container:$TS $CURL -sS -m 10 -x http://egress:3128 -p telnet://$SMTP_HOST:587 </dev/null | grep -q '^220'"

echo "Layer 2: egress bridge (host firewall)"
check "port 80 to the internet is dropped"                  blocked on_bridge -sS -m 5 -o /dev/null http://example.com
check "the host itself (bridge gateway) is unreachable"     blocked on_bridge -sS -m 5 -o /dev/null http://172.31.250.1:8080
if [ -n "$HOST_TS_IP" ]; then
  check "the host's tailnet address is unreachable"         blocked on_bridge -sS -m 5 -o /dev/null -k "https://$HOST_TS_IP"
fi
check "HTTPS to the internet passes this layer (the proxy is the strict one)" ok on_bridge -sS -m 10 -o /dev/null https://example.com

[ "$fails" -eq 0 ] && echo "all checks passed" || echo "$fails check(s) failed"
exit "$fails"

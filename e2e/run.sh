#!/bin/sh
# Runs the browser tests on demand. One run at a time (flock). Builds the dev
# server and the test binary first (this step has network access, for Go
# modules), then runs app, browser, and tests on an isolated internal network,
# and always tears everything down afterwards.
#
#   ./e2e/run.sh
#
# Results: e2e/out/artifacts (axe reports, accessibility tree, screenshots).
# They come from the tiny-kv fixture only. Never commit screenshots from a run
# against a real snapshot.
set -eu
cd "$(dirname "$0")/.."
ROOT=$(pwd)
LOCK=/run/lock/ipa-e2e.lock
exec 9>"$LOCK"
if ! flock -n 9; then
  echo "another browser test run is in progress" >&2
  exit 1
fi

GOCACHE_DIR=${GOCACHE_DIR:-$HOME/.cache/ipa-e2e/go-build}
GOMOD_DIR=${GOMOD_DIR:-$HOME/.cache/ipa-e2e/go-mod}
mkdir -p "$GOCACHE_DIR" "$GOMOD_DIR" e2e/out/bin
rm -rf e2e/out/artifacts && mkdir -p e2e/out/artifacts && chmod 0777 e2e/out/artifacts

docker run --rm -v "$ROOT":/src -v "$GOCACHE_DIR":/root/.cache/go-build -v "$GOMOD_DIR":/go/pkg/mod \
  -w /src -e CGO_ENABLED=0 golang:1.27 sh -c '
    go build -trimpath -o e2e/out/bin/devserver ./cmd/devserver &&
    cd e2e && go test -c -trimpath -o out/bin/e2e.test .'

compose() { docker compose -f e2e/compose.yaml "$@"; }
cleanup() {
  compose logs --no-color webapp webapp-envato browser > e2e/out/artifacts/compose.log 2>&1 || true
  compose down -v --remove-orphans >/dev/null 2>&1 || true
}
trap cleanup EXIT INT TERM
# Extra arguments go to the test binary, e.g. ./e2e/run.sh -test.run TestBrowser
if [ $# -gt 0 ]; then
  compose run --rm runner /out/e2e.test -test.v -test.timeout 5m "$@"
else
  compose run --rm runner
fi

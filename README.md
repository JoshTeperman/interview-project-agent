# interview-project-agent

A private, read-only web chat for interviewers. They sign in with an emailed one-time code and ask about a project's code and the approach taken. Answers come from a read-only snapshot of the code and its paper trail. Each milestone's design and decisions are in [docs/changes](docs/changes), and built behaviour is in [docs/specs](docs/specs).

> Status: M3 (web UI). Interviewers sign in with an emailed code and chat in the browser, with live progress and cited answers. Deployment (M4) is in progress; see below. See [docs/specs/ui.md](docs/specs/ui.md), [docs/specs/agent.md](docs/specs/agent.md), and [docs/specs/auth.md](docs/specs/auth.md).

## Configuration

All settings come from environment variables; see [.env.example](.env.example) and [docs/specs/config.md](docs/specs/config.md). The server refuses to start (exit code 2) if a required value is missing or invalid, and lists every problem at once. Secret values are never printed.

## Run locally

```sh
go test ./...
CGO_ENABLED=0 go build -o bin/server ./cmd/server
set -a; . ./.env; set +a; SNAPSHOT_DIR=/path/to/snapshot ./bin/server
curl localhost:8080/healthz
```

## Compare providers

`cmd/compare` asks the same questions of OpenAI and Anthropic (whichever have API keys set) and writes a Markdown report. It calls the real APIs, so each run is billed.

```sh
go run ./cmd/compare -snapshot evaluation/fixtures/tiny-kv -questions evaluation/questions.txt -out compare.md
```

## Deploy

The production stack runs the app behind its own Tailscale Funnel node, with no published ports and outbound traffic limited to an allowlist (OpenAI, Anthropic, the SMTP host, and Tailscale itself) through an egress proxy ([Smokescreen](https://github.com/stripe/smokescreen)). See [docs/specs/deploy.md](docs/specs/deploy.md).

```sh
cp .env.example .env                        # then fill it in
TS_AUTHKEY=tskey-auth-... ./deploy/up.sh    # first run
./deploy/verify.sh                          # egress checks
./deploy/down.sh                            # take it offline (--purge to remove everything)
```

The image build needs BuildKit (`docker-buildx`). Go's build cache persists between builds, so only the first build compiles the standard library; later builds take seconds.

All containers run as non-root users on read-only root filesystems, with all capabilities dropped and memory caps. The snapshot directory (`SNAPSHOT_HOST_DIR`) is mounted read-only.

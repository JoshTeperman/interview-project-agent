# Build a static binary, then ship it on a distroless non-root base (S-D8).
FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# The build cache persists across image builds (BuildKit), so only the first
# build compiles the standard library (~47 s on the 2-vCPU VPS). Clear it with
# `docker builder prune`.
RUN --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/server ./cmd/server && \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/egressproxy ./cmd/egressproxy

# distroless/static ships CA certificates (needed for HTTPS and SMTP STARTTLS)
# and runs as uid 65532 ("nonroot").
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/server /server
COPY --from=build /out/egressproxy /egressproxy
USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/server"]

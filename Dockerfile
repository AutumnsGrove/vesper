# syntax=docker/dockerfile:1
#
# The Vesper image. CI builds it for linux/amd64 and linux/arm64 and publishes it to
# ghcr.io/autumnsgrove/vesper; the potato pulls a finished image by digest and never builds one
# (AGENTS.md, docs/INSTALL.md).
#
# Both build stages run on the build machine's own architecture (`--platform=$BUILDPLATFORM`), so
# nothing runs under emulation: the frontend build is plain JS, and Go cross-compiles for the target
# without a toolchain of its own. Only the small final stage is assembled per target.

# --- frontend ----------------------------------------------------------
# web/build/ is not committed (only a placeholder is), so it is built here from web/src every time.
FROM --platform=$BUILDPLATFORM node:26-bookworm-slim AS web-build
WORKDIR /web
# pnpm is pinned in package.json, and the versions here and in CI have to agree or the lockfile
# disagrees with itself. Only the manifest and the lockfile are copied first, so a source-only change
# reuses the install layer.
COPY web/package.json web/pnpm-lock.yaml ./
# Not `corepack`: the Node distribution stopped shipping it at Node 25, so the pnpm version is installed
# directly and pinned to the one in web/package.json, docs/BUILD.md and ci.yml.
RUN npm install --global pnpm@10.32.1 && pnpm install --frozen-lockfile
COPY web/ ./
RUN pnpm run build

# --- Go ----------------------------------------------------------------
FROM --platform=$BUILDPLATFORM golang:1.27.4-alpine AS go-build
WORKDIR /src
# There is no go.sum yet, because there are no outside Go dependencies. The first one makes this
# `COPY go.mod go.sum ./` and `RUN go mod download`.
COPY go.mod ./
COPY . .
COPY --from=web-build /web/build ./web/build

# VERSION is r<commit count>.<short sha>, passed in by CI, so /healthz names the commit the image was
# built from. A local `docker build` reports dev-docker, which is the honest answer for an image
# nobody can place.
ARG VERSION=dev-docker
ARG TARGETOS
ARG TARGETARCH
# CGO_ENABLED=0 is the invariant, not a flag of convenience: the binary is fully static, which is what
# lets it run in an image with no libc, no shell and nothing else in it.
RUN --mount=type=cache,target=/root/.cache/go-build,id=vesper-go-${TARGETOS}-${TARGETARCH} \
    CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath \
        -ldflags="-s -w -X github.com/AutumnsGrove/vesper/internal/version.Version=${VERSION}" \
        -o /out/vesper ./cmd/vesper

# --- runtime -----------------------------------------------------------
# Distroless: the program, CA certificates and the tzdata, nothing else. No shell, no package manager,
# no libc. That is why the health check is `vesper healthcheck` (a subcommand) rather than curl:
# there is no curl, and a check that shells out would need a shell added back to the image.
FROM gcr.io/distroless/static-debian12:nonroot

LABEL org.opencontainers.image.source="https://github.com/AutumnsGrove/vesper" \
      org.opencontainers.image.description="Vesper: a book that reads to you, and shows you where it is"

COPY --from=go-build /out/vesper /app/vesper

# Runs as uid 1000, the same user that owns ./data on the potato (docker-compose.yml overrides it with
# the installing user's ids). The process listens on loopback and refuses anything else in code, so
# the compose file joins the host network rather than publishing a port.
USER 1000:1000
EXPOSE 8900

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
    CMD ["/app/vesper", "healthcheck"]

ENTRYPOINT ["/app/vesper"]
CMD ["serve"]

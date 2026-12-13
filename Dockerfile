# Slipway container image. The build is fully offline: every RUN
# step uses --network=none and all inputs come from the host through named build contexts:
#
#   vendor     Go modules           go mod vendor -o .cache/docker/vendor
#   pnpmexe    pnpm linux-musl exe  npm pack @pnpm/exe.linux-x64-musl@12.26.0 (in .cache/docker/pnpm)
#   pnpmstore  pnpm content store   pnpm store path (holds the linux-musl bindings thanks to
#                                   supportedArchitectures in pnpm-workspace.yaml)
#
# Build with (scripts/setup.ps1 and scripts/setup.sh prepare the three inputs and run it):
#   docker buildx build --platform linux/amd64 --load --build-context vendor=.cache/docker/vendor \
#     --build-context pnpmexe=.cache/docker/pnpm --build-context pnpmstore=<pnpm store path> \
#     -t slipway:dev .
# The vendored native packages are linux/amd64, so the image is built for that platform.
#
# No "# syntax=" directive on purpose: it would pull the Dockerfile frontend image. The frontend
# built into BuildKit supports RUN --mount and --network.

# --- Website -------------------------------------------------------------------------------------
FROM node:26.14.0-alpine3.25@sha256:454d0b047f8c94058fee4e5c4c05c6ff84eb61989321c334cbb6f343f295a9eb AS web
WORKDIR /src
ENV CI=true
RUN --network=none --mount=type=bind,from=pnpmexe,target=/pnpmexe \
    mkdir -p /opt/pnpm \
 && tar -xzf /pnpmexe/pnpm-exe.linux-x64-musl-12.26.0.tgz -C /opt/pnpm --strip-components=1 \
 && ln -s /opt/pnpm/pnpm /usr/local/bin/pnpm \
 && pnpm --version
# The pnpm workspace sits at the repository root: the website plus the kit's ui package from the
# webmcp-kit submodule.
COPY package.json pnpm-lock.yaml pnpm-workspace.yaml .npmrc ./
COPY web/package.json ./web/
COPY webmcp-kit/web/package.json ./webmcp-kit/web/
# pnpm appends the store version to --store-dir, so the host's v11 store is mounted at
# /pnpm-store/v11. The release-age and trust policies need full registry metadata, which only an
# online install has; they are enforced on the host, where every lockfile change is installed and
# verified. Here pnpm installs exactly those lockfile entries, integrity-checked, without network.
# The mount is "rw" (writes are discarded): pnpm reads the store index, an SQLite database in WAL
# mode, which cannot be opened in a read-only directory unless its -wal and -shm files happen to exist.
RUN --network=none --mount=type=bind,from=pnpmstore,target=/pnpm-store/v11,rw \
    pnpm install --offline --frozen-lockfile --store-dir=/pnpm-store --package-import-method=copy \
      --config.trust-policy=off --config.minimum-release-age=0
COPY webmcp-kit/web/index.ts webmcp-kit/web/theme.js ./webmcp-kit/web/
COPY webmcp-kit/web/components ./webmcp-kit/web/components
COPY webmcp-kit/web/lib ./webmcp-kit/web/lib
COPY webmcp-kit/web/styles ./webmcp-kit/web/styles
COPY webmcp-kit/web/icons/icons.json webmcp-kit/web/icons/index.ts ./webmcp-kit/web/icons/
COPY web/index.html web/svelte.config.js web/vite.config.ts web/tsconfig.json ./web/
COPY web/src ./web/src
# Call vite directly: `pnpm run` would re-verify node_modules against the store, which is only
# mounted during install, and try to recreate it.
WORKDIR /src/web
RUN --network=none ./node_modules/.bin/vite build

# --- Server binary -------------------------------------------------------------------------------
FROM golang:1.27.4-trixie@sha256:0265811751813d84b20ece57dc7af6c2f9832595c5e8dc3d138f05aca9f9bf28 AS server
WORKDIR /src
ENV CGO_ENABLED=0 GOTOOLCHAIN=local GOPROXY=off GOFLAGS=-mod=vendor
COPY go.mod go.sum ./
COPY --from=vendor / ./vendor/
COPY cmd ./cmd
COPY internal ./internal
COPY web/embed.go web/embed_none.go ./web/
COPY --from=web /src/web/dist ./web/dist
ARG VERSION=dev
RUN --network=none --mount=type=cache,target=/root/.cache/go-build \
    go build -trimpath -tags embedweb -ldflags "-s -w -X main.version=${VERSION}" -o /out/slipway ./cmd/slipway \
 && mkdir -p /out/data

# --- Runtime (default target) ---------------------------------------------------------------------
FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
ARG VERSION=dev
LABEL org.opencontainers.image.title="Slipway" \
      org.opencontainers.image.description="Publish, index and version build artifacts and changelogs from agent-driven projects" \
      org.opencontainers.image.version="${VERSION}"
COPY --from=server /out/slipway /slipway
COPY --from=server --chown=65532:65532 /out/data /data
ENV SLIPWAY_DATA_DIR=/data
USER 65532:65532
VOLUME /data
EXPOSE 8484
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 CMD ["/slipway", "healthcheck"]
ENTRYPOINT ["/slipway"]

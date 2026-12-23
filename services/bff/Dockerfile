# BFF: the panel's API (TypeScript on Node 26, run directly with type stripping). Build context: repository root.
#   docker build -f services/bff/Dockerfile .
# Type check and unit tests run inside the build: the final image only exists if they pass.
ARG NODE_IMAGE=node:26.15.1-trixie-slim@sha256:a74d637856659a6f5bb7e8e815a0c9c0be1901711ae0d0279c1e8a53e8d0c27e
ARG RUNTIME_IMAGE=gcr.io/distroless/nodejs26-debian13:nonroot@sha256:1999add58ac3e8267655ac284abb7a518edd4bc39c2d41fa77beb50844421661
ARG GO_IMAGE=golang:1.27.5-alpine3.25@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa

# Container healthcheck: the distroless image has no shell or curl (services/go/cmd/probe).
FROM ${GO_IMAGE} AS probe
ENV CGO_ENABLED=0 GOTOOLCHAIN=local GOFLAGS=-mod=readonly
WORKDIR /src
COPY services/go/go.mod services/go/go.sum ./
COPY services/go/cmd/probe ./cmd/probe
RUN go build -trimpath -ldflags="-s -w" -o /probe ./cmd/probe

FROM ${NODE_IMAGE} AS build
WORKDIR /app
COPY services/bff/package.json services/bff/package-lock.json services/bff/.npmrc ./
# Exact versions from the lockfile, no install scripts.
RUN --mount=type=cache,target=/root/.npm npm ci --ignore-scripts --no-audit --no-fund
COPY services/bff/tsconfig.json ./
COPY services/bff/src ./src
COPY services/bff/test ./test
RUN ./node_modules/.bin/tsc --noEmit -p tsconfig.json \
 && node --test test/*.test.ts \
 && npm prune --omit=dev --ignore-scripts --no-audit --no-fund

FROM ${RUNTIME_IMAGE}
WORKDIR /app
COPY --from=build /app/package.json ./package.json
COPY --from=build /app/node_modules ./node_modules
COPY --from=build /app/src ./src
COPY --from=probe /probe /probe
ENV NODE_ENV=production
USER 65532:65532
EXPOSE 4000
CMD ["--max-old-space-size=80", "--disable-proto=delete", "src/main.ts"]

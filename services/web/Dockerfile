# Panel (Next.js production build, standalone server). Build context: repository root.
#   docker build -f services/web/Dockerfile .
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
ENV NEXT_TELEMETRY_DISABLED=1
COPY services/web/package.json services/web/package-lock.json services/web/.npmrc ./
# Exact versions from the lockfile, no install scripts.
RUN --mount=type=cache,target=/root/.npm npm ci --no-audit --no-fund
COPY services/web/next.config.mjs services/web/jsconfig.json services/web/proxy.js ./
COPY services/web/app ./app
COPY services/web/lib ./lib
COPY services/web/public ./public
RUN node --max-old-space-size=1024 node_modules/next/dist/bin/next build

FROM ${RUNTIME_IMAGE}
WORKDIR /app
COPY --from=build /app/.next/standalone ./
COPY --from=build /app/.next/static ./.next/static
COPY --from=build /app/public ./public
COPY --from=probe /probe /probe
ENV NODE_ENV=production HOSTNAME=0.0.0.0 PORT=3000 NEXT_TELEMETRY_DISABLED=1
USER 65532:65532
EXPOSE 3000
CMD ["--max-old-space-size=96", "--disable-proto=delete", "server.js"]

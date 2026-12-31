# Go services (telemetry, audit, yard and alerts). Build context: repository root.
#   docker build -f services/go/Dockerfile --build-arg SERVICE=telemetry .
# Unit and contract tests run inside the build: the final image only exists if they pass.
ARG GO_IMAGE=golang:1.27.5-alpine3.25@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa
ARG RUNTIME_IMAGE=gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5

FROM ${GO_IMAGE} AS deps
ENV CGO_ENABLED=0 GOTOOLCHAIN=local GOFLAGS=-mod=readonly
WORKDIR /src/services/go
COPY services/go/go.mod services/go/go.sum ./
RUN --mount=type=cache,target=/root/go/pkg/mod go mod download && go mod verify

FROM deps AS test
COPY contracts /src/contracts
COPY services/go /src/services/go
RUN --mount=type=cache,target=/root/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    test -z "$(gofmt -l .)" || { gofmt -l .; echo "gofmt: arquivos fora do padrão"; exit 1; } ; \
    go vet ./... && go test -count=1 ./... && touch /tmp/tests-passed

FROM deps AS build
ARG SERVICE
COPY --from=test /tmp/tests-passed /tmp/tests-passed
COPY services/go /src/services/go
RUN --mount=type=cache,target=/root/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    test -n "${SERVICE}" && go build -trimpath -ldflags="-s -w" -o /out/service ./cmd/${SERVICE}

FROM ${RUNTIME_IMAGE}
COPY --from=build /out/service /service
COPY seed/warehouse.json /seed/warehouse.json
USER 65532:65532
ENTRYPOINT ["/service"]

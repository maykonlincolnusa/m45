# .NET services (inventory, orders). Build context: repository root.
#   docker build -f services/dotnet/Dockerfile --build-arg SERVICE=Torre.Inventory --target inventory .
#   docker build -f services/dotnet/Dockerfile --build-arg SERVICE=Torre.Orders --target orders .
# Unit and contract tests run inside the build: the final image only exists if they pass.
ARG SDK_IMAGE=mcr.microsoft.com/dotnet/sdk:10.0.405@sha256:75e4e163eab3277548a21815b44d3ac4aef3ecfd86150ab7543ba9074555dc2e
ARG RUNTIME_IMAGE=mcr.microsoft.com/dotnet/aspnet:10.0.16-resolute-chiseled@sha256:46ef8465d7570b0068477c94d96184cd7eab8c2413050aa7ea1f9f92e7018c9a
ARG GO_IMAGE=golang:1.27.5-alpine3.25@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa

# Container healthcheck: chiseled images have no shell or curl (services/go/cmd/probe).
FROM ${GO_IMAGE} AS probe
ENV CGO_ENABLED=0 GOTOOLCHAIN=local GOFLAGS=-mod=readonly
WORKDIR /src
COPY services/go/go.mod services/go/go.sum ./
COPY services/go/cmd/probe ./cmd/probe
RUN go build -trimpath -ldflags="-s -w" -o /probe ./cmd/probe

FROM ${SDK_IMAGE} AS restore
ENV DOTNET_CLI_TELEMETRY_OPTOUT=1 DOTNET_NOLOGO=1 DOTNET_SKIP_FIRST_TIME_EXPERIENCE=1
WORKDIR /src/services/dotnet
COPY services/dotnet/Directory.Build.props services/dotnet/Directory.Packages.props ./
COPY services/dotnet/src/Torre.Messaging/Torre.Messaging.csproj services/dotnet/src/Torre.Messaging/packages.lock.json src/Torre.Messaging/
COPY services/dotnet/src/Torre.Inventory/Torre.Inventory.csproj services/dotnet/src/Torre.Inventory/packages.lock.json src/Torre.Inventory/
COPY services/dotnet/src/Torre.Orders/Torre.Orders.csproj services/dotnet/src/Torre.Orders/packages.lock.json src/Torre.Orders/
COPY services/dotnet/tests/Torre.Inventory.Tests/Torre.Inventory.Tests.csproj services/dotnet/tests/Torre.Inventory.Tests/packages.lock.json tests/Torre.Inventory.Tests/
COPY services/dotnet/tests/Torre.Orders.Tests/Torre.Orders.Tests.csproj services/dotnet/tests/Torre.Orders.Tests/packages.lock.json tests/Torre.Orders.Tests/
RUN --mount=type=cache,target=/root/.nuget/packages \
    dotnet restore tests/Torre.Inventory.Tests/Torre.Inventory.Tests.csproj --locked-mode \
 && dotnet restore tests/Torre.Orders.Tests/Torre.Orders.Tests.csproj --locked-mode

FROM restore AS test
COPY contracts /src/contracts
COPY services/dotnet/src src
COPY services/dotnet/tests tests
RUN --mount=type=cache,target=/root/.nuget/packages \
    dotnet build tests/Torre.Inventory.Tests/Torre.Inventory.Tests.csproj -c Release --no-restore \
 && dotnet build tests/Torre.Orders.Tests/Torre.Orders.Tests.csproj -c Release --no-restore \
 && dotnet tests/Torre.Inventory.Tests/bin/Release/net10.0/Torre.Inventory.Tests.dll \
 && dotnet tests/Torre.Orders.Tests/bin/Release/net10.0/Torre.Orders.Tests.dll \
 && touch /tmp/tests-passed

FROM test AS build
ARG SERVICE
RUN --mount=type=cache,target=/root/.nuget/packages \
    test -f /tmp/tests-passed \
 && dotnet publish "src/${SERVICE}/${SERVICE}.csproj" -c Release --no-restore -o /app \
 && rm -f /app/*.pdb

FROM ${RUNTIME_IMAGE} AS runtime
ENV DOTNET_gcServer=0 DOTNET_GCHeapAffinitizeMask=1 DOTNET_TieredPGO=0 DOTNET_GCConserveMemory=7 \
    ASPNETCORE_HTTP_PORTS= \
    CONTRACTS_DIR=/contracts/events SEED_PATH=/seed/warehouse.json
COPY --from=build /app /app
COPY --from=probe /probe /probe
COPY contracts/events /contracts/events
COPY seed/warehouse.json /seed/warehouse.json
# The chiseled image's non-root user ("app").
USER 1654
WORKDIR /app

# One final stage per service, since the exec form takes no variables.
FROM runtime AS orders
ENTRYPOINT ["dotnet", "/app/Torre.Orders.dll"]

FROM runtime AS inventory
ENTRYPOINT ["dotnet", "/app/Torre.Inventory.dll"]

# 0001. Versões fixadas na Fase 1

- Data: 2026-12-23 (Etapa 0)
- Situação: aceita

## Contexto

A regra do projeto é consultar a versão estável atual de cada dependência e fixar a versão exata. As versões abaixo foram lidas nas fontes oficiais em 2026-12-23. Toda imagem de contêiner foi conferida no registro: todas têm variante `linux/arm64` nativa.

## Decisão

### Runtimes e imagens base

| Componente | Versão | Imagem | Observação |
| --- | --- | --- | --- |
| .NET | SDK 10.0.405 / runtime 10.0.16 | `mcr.microsoft.com/dotnet/sdk:10.0.405`, `mcr.microsoft.com/dotnet/aspnet:10.0.16-resolute-chiseled` | LTS. Imagem *chiseled*: sem shell, usuário sem root |
| Go | 1.27.5 | `golang:1.27.5-alpine3.25` (build), `gcr.io/distroless/static-debian13:nonroot` (execução) | Digest da distroless fixado na Etapa 2 |
| Node.js | 26.15.1 (LTS "Lithium", ativa desde 2026-10-28) | `node:26.15.1-alpine3.25` | |
| Python | 3.15.3 | `python:3.15.3-slim-trixie` | Pacotes binários usados já têm wheel para cp315/aarch64 |

### Infraestrutura

| Componente | Versão | Imagem |
| --- | --- | --- |
| PostgreSQL + TimescaleDB (Apache 2) | PG 18 + TimescaleDB 2.24.0 | `timescale/timescaledb:2.24.0-pg18-oss` |
| Redpanda | v26.3.2 | `redpandadata/redpanda:v26.3.2` |
| Mosquitto | 2.1.4 | `eclipse-mosquitto:2.1.4-alpine` |
| Keycloak | 26.8.4 | `quay.io/keycloak/keycloak:26.8.4` |
| dbmate (migrações) | 2.39.0 | `ghcr.io/amacneil/dbmate:2.39.0` |

### Bibliotecas

| Pilha | Pacotes |
| --- | --- |
| .NET | Npgsql 11.0.0 (alvo net10.0), Dapper 2.1.100, Confluent.Kafka 2.16.0, Grpc.AspNetCore 2.85.0, Grpc.Net.Client 2.85.0, Grpc.Tools 2.86.0, Google.Protobuf 3.37.1, JsonSchema.Net 9.7.3, xunit.v3 4.0.4, Microsoft.NET.Test.Sdk 18.13.0, OpenTelemetry.Extensions.Hosting 1.22.0 |
| Go | github.com/twmb/franz-go v1.22.5, github.com/jackc/pgx/v5 v5.13.0, github.com/eclipse/paho.mqtt.golang v1.5.2, github.com/santhosh-tekuri/jsonschema/v6 v6.0.3 |
| BFF (Node) | fastify 5.12.10, @fastify/cors 11.4.3, @fastify/rate-limit 11.3.1, @fastify/helmet 13.2.1, jose 6.3.1, @platformatic/kafka 2.24.0, ajv 8.20.0, ajv-formats 3.0.1, typescript 7.1.2, vitest 5.1.2, @types/node 26.6.12 |
| Painel | next 16.5.3, react 19.3.1, react-dom 19.3.1, @types/react 19.3.4, uplot 1.6.32, typescript 7.1.2 |
| Simulador e testes de aceite | paho-mqtt 2.2.0, pytest 9.2.0, httpx 0.29.0, psycopg[binary] 3.3.11, jsonschema 4.26.0 |
| Ferramentas e CI | buf 1.76.0, gitleaks 8.30.1, trivy 0.77.0, k6 2.4.0 (Etapa 7, ver riscos) |

### Exceções conscientes à regra "versão mais nova"

1. **TimescaleDB 2.24.0 em vez de 2.32.3.** O PostgreSQL Flexible Server da Azure oferece o TimescaleDB 2.24.0 no PG 15 a 18 e não oferece no PG 19. Rodar localmente a mesma versão evita surpresa na Etapa 8. Custo: o PostgreSQL dessa imagem é uma versão menor mais antiga do PG 18. Isso é aceitável numa demonstração local sem porta exposta. A versão será revista na Etapa 8, quando a lista da Azure for consultada de novo.
2. **PostgreSQL 18 em vez de 19.** Mesmo motivo: o TimescaleDB ainda não tem imagem para o PG 19 e a Azure não oferece a extensão no PG 19.
3. **Cliente MQTT em Go: `paho.mqtt.golang` 1.x** em vez do `paho.golang` (0.x), por ser a linha estável.

### Escolhas que vale explicar

- **Kafka no Node: `@platformatic/kafka`.** O `kafkajs` não recebe versão desde 2023. A biblioteca escolhida é JavaScript puro, então não há módulo nativo para compilar em arm64 e amd64 e a memória fica sob controle do V8. Ela aceita SASL PLAIN e OAUTHBEARER, que o Event Hubs exige. Alternativa, se der problema: `@confluentinc/kafka-javascript` 1.11.1.
- **Kafka no .NET: `Confluent.Kafka` (librdkafka).** As filas internas da librdkafka vêm grandes por padrão. Nos serviços .NET elas serão reduzidas (`queued.max.messages.kbytes`, `queue.buffering.max.kbytes`) para caber no limite do contêiner.
- **TypeScript 7 com Next.js.** O TypeScript 7 é o compilador nativo e não tem a API JavaScript antiga. O Next 16.5 checa tipos pelo `tsc` do projeto (`experimental.useTypeScriptCli`). Se isso falhar na Etapa 6, o painel volta ao TypeScript 6.0.3 e a mudança é registrada aqui.
- **Teste de carga MQTT.** A extensão `xk6-mqtt` não sai desde 2025-10 e a compatibilidade com o k6 2.x não foi verificada. Na Etapa 7 eu testo; se não funcionar, a carga sai de um gerador em Go com o mesmo cliente MQTT.
- **GitHub Actions fixadas por SHA do commit.** Em março de 2026 as tags das actions do Trivy foram sequestradas (GHSA-69fq-xp46-6x23). Por isso, toda action no CI é referenciada por SHA completo, nunca por tag.

### Atualizações na Etapa 2

| Item | Versão fixada | Observação |
| --- | --- | --- |
| Build Go | `golang:1.27.5-alpine3.25@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa` | |
| Execução Go | `gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5` | |
| Python | `python:3.15.3-slim-trixie@sha256:614f36057c9e5cc2d5e0f537d9e6986170e27bc010d05aefe969ab3e11da9f5f` | |
| dbmate | `ghcr.io/amacneil/dbmate:2.39.0@sha256:cf738768465232029c7f74bf0512f8e7d3a50e074ee59dcdc36843b5916b46a4` | |
| `golang.org/x/net` (indireta) | v0.65.0 | Subiu de v0.55.0 por 5 CVEs HIGH ([0008](0008-seguranca-das-imagens.md)) |
| `kafka-python` (testes de aceite) | 3.0.13 | Python puro, Apache-2.0; lê os eventos do barramento nos testes |

### Atualizações na Etapa 3

| Item | Versão fixada | Observação |
| --- | --- | --- |
| SDK .NET | `mcr.microsoft.com/dotnet/sdk:10.0.405@sha256:75e4e163eab3277548a21815b44d3ac4aef3ecfd86150ab7543ba9074555dc2e` | |
| Execução .NET | `mcr.microsoft.com/dotnet/aspnet:10.0.16-resolute-chiseled@sha256:46ef8465d7570b0068477c94d96184cd7eab8c2413050aa7ea1f9f92e7018c9a` | Sem shell; usuário `app` (1654) |
| `Microsoft.AspNetCore.Authentication.JwtBearer` | 10.0.16 | Mesma versão do runtime |
| `xunit.runner.visualstudio` | 4.0.2 | |
| `Microsoft.Bcl.Cryptography` (transitiva) | 10.0.16 | A 10.0.2, trazida pelo JwtBearer, tem o GHSA-jhxf-6qff-p2jg. A auditoria do NuGet barrou o build, e a versão foi fixada pela pinagem transitiva central |

O NuGet restaura com `packages.lock.json` e `--locked-mode` no build da imagem.

### Atualizações da camada de segurança (depois da Etapa 4)

| Item | Versão fixada | Observação |
| --- | --- | --- |
| `github.com/golang-jwt/jwt/v5` | v5.4.0 | Validação do token na telemetria; consultada em `proxy.golang.org` |
| `h2` (testes) | 4.4.1 | HTTP/2 sem TLS, para testar o gRPC do estoque; dependências `hpack` 4.2.0 e `hyperframe` 6.2.1 (`pypi.org`) |
| `github/codeql-action` | v4.39.7 (`536ab0cf61cdc964bbc218ac93b5274e7c297b2c`) | Fixada por SHA; consultada na API de tags do GitHub |

## Consequências

- As versões de patch podem andar entre hoje e a etapa que usa cada dependência. Ao introduzir uma dependência, a versão é conferida de novo e qualquer mudança é anotada aqui.
- O NuGet usa versões centralizadas (`Directory.Packages.props`), o npm usa `package-lock.json` e o Go usa `go.sum`.

## Fontes consultadas

- .NET: `builds.dotnet.microsoft.com/dotnet/release-metadata/10.0/releases.json` e `mcr.microsoft.com/v2/dotnet/*/tags/list`
- Go: `go.dev/dl/?mode=json`; Node: `nodejs.org/dist/index.json`; Python e PostgreSQL: `endoflife.date/api`
- Imagens: API do Docker Hub, `quay.io/api/v1/repository/keycloak/keycloak/tag` e `docker buildx imagetools inspect`
- Pacotes: `api.nuget.org`, `proxy.golang.org`, `registry.npmjs.org`, `pypi.org/pypi`, API de releases do GitHub
- TimescaleDB na Azure: <https://learn.microsoft.com/en-us/azure/postgresql/extensions/concepts-extensions-versions>
- Next.js e TypeScript 7: <https://nextjs.org/docs/app/api-reference/config/next-config-js/useTypeScriptCli>
- Incidente do Trivy: <https://github.com/aquasecurity/trivy/security/advisories/GHSA-69fq-xp46-6x23>

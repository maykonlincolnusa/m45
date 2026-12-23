# 0005. Organização do código por linguagem

- Data: 2026-12-23 (Etapa 0)
- Situação: aceita

## Contexto

`inventory` e `orders` (.NET) precisam do mesmo outbox transacional, consumidor idempotente, envio para a DLQ, envelope CloudEvents e endpoints de saúde. `telemetry` e `audit` (Go) também compartilham consumo Kafka, envelope e saúde. É justamente o código mais arriscado, e copiá-lo seria pedir divergência.

## Decisão

- `services/dotnet/`: uma solução com `Torre.Messaging` (código comum), `Torre.Inventory`, `Torre.Orders` e os testes. Versões centralizadas em `Directory.Packages.props`.
- `services/go/`: um módulo com `cmd/telemetry`, `cmd/audit` e `internal/` comum.
- `services/bff`, `services/web` e `services/simulator`: um projeto cada.
- Cada serviço continua com a **própria imagem, o próprio processo, o próprio banco e o próprio Dockerfile**. O que se compartilha é só código de biblioteca, nunca dados.
- As migrações SQL ficam junto do serviço dono do banco.

## Alternativa descartada

Uma pasta isolada por serviço, com o código comum duplicado: mais simples de ler, mas duplica justamente as partes que precisam ser idênticas (idempotência, DLQ e outbox).

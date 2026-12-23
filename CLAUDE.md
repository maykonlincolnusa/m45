# TORRE: instruções para o Claude Code

Torre de controle para galpões logísticos. **Fase 1: núcleo do galpão + farma.** Demonstração técnica com dados simulados.

- Especificação: [prompt-fase-1-farma.md](prompt-fase-1-farma.md)
- Plano: [docs/plano-fase-1.md](docs/plano-fase-1.md)
- Andamento: [docs/PROGRESSO.md](docs/PROGRESSO.md)
- Decisões: [docs/decisoes/](docs/decisoes/)

## Regras de trabalho

- Trabalhar por etapas (0 a 8). Ao fim de cada uma: rodar os testes, mostrar a saída real, atualizar `docs/PROGRESSO.md`, fazer commit local e **parar para o usuário testar**.
- Nunca dizer que funciona sem ter executado. Se falhou, mostrar o erro.
- Sem mock no lugar de comportamento prometido. Só o galpão e os sensores são simulados, e isso aparece na tela.
- Nenhum número de desempenho sem medição; informar comando e máquina.
- Sem push, recurso em nuvem ou custo sem confirmação. Etapa 8 (Azure) só depois de "pode preparar a Azure".
- Decisão pequena: escolher e registrar em `docs/decisoes/`. Perguntar só quando mudar escopo, custo ou segurança.
- Versões exatas, consultadas na fonte oficial antes de fixar. Nunca `latest`.
- Código, nomes técnicos e commits em inglês. Telas, mensagens ao usuário e documentação em pt-BR.
- Construir só a Fase 1: nenhuma pasta, stub ou código de fase futura.
- Nenhum nome de empresa, marca ou pessoa real no repositório. Nada que sugira cliente real, uso em produção ou certificação.
- Escopo ajustado ([decisão 0004](docs/decisoes/0004-escopo-depositante-e-nucleo-neutro.md)): uma instalação por empresa (não é SaaS, sem multi-inquilino); depositante (dono do estoque) no modelo; regras de segmento como configuração.

## Restrições técnicas

- Mac Apple Silicon com 8 GB de RAM; VM do Docker com 4 GB. Soma dos limites de memória do compose ≤ 3072 MiB, **somando todos os profiles**, com limite em cada contêiner ([decisão 0002](docs/decisoes/0002-orcamento-de-memoria.md)). Medir com `docker stats` ao fim de cada etapa.
- No host, só Docker e Git. Build e teste em contêiner. `COMPOSE_PARALLEL_LIMIT=1`. Imagens arm64 nativas, sem emulação.
- Compatibilidade com a Azure: TimescaleDB só com hypertable e `time_bucket` (sem continuous aggregates, compressão ou retenção); no máximo 5 tópicos; sem compaction e sem transações Kafka; toda configuração por variável de ambiente; OIDC padrão; `/health/live` e `/health/ready`; SIGTERM sem perder mensagem.
- Só `web`, `bff` e Keycloak expõem porta, sempre em `127.0.0.1`.
- Scripts em bash 3.2 (o do macOS).
- Nunca apagar contêiner, imagem ou volume que não seja da TORRE.

## Comandos

| Comando | O que faz | Disponível desde |
| --- | --- | --- |
| `scripts/check-env.sh` | Confere Docker, memória da VM, disco, portas e outros contêineres | Etapa 0 |
| `scripts/check-compose.sh` | Soma dos limites de memória (todos os profiles) e regra de portas | Etapa 1 |
| `scripts/gen-env.sh [--force]` | Cria o `.env` com segredos aleatórios | Etapa 1 |
| `scripts/up.sh [profile...]` | Gera o `.env` se faltar, constrói uma imagem por vez e sobe | Etapa 1 |
| `scripts/down.sh` | Para a TORRE e mantém os dados | Etapa 1 |
| `scripts/test.sh [--static]` | Testes de contrato, seed, infraestrutura (e depois aceite), em contêiner | Etapa 1 |
| `scripts/reset.sh [--yes] [--new-secrets]` | Apaga contêineres, volumes e imagens locais da TORRE e sobe do zero | Etapa 1 |
| `scripts/demo.sh` | Executa a cena completa e imprime cada passo com horário | Etapa 6 |

## Mapa dos serviços

| Serviço | Linguagem | Pasta | Banco | Responsabilidade |
| --- | --- | --- | --- | --- |
| `inventory` | C# / .NET 10 | `services/dotnet/src/Torre.Inventory` | `inventory` | Produtos, lotes, posições, movimentações, quarentena; servidor gRPC de baixa |
| `orders` | C# / .NET 10 | `services/dotnet/src/Torre.Orders` | `orders` | Pedidos, reserva, separação, expedição, docas |
| `telemetry` | Go | `services/go/cmd/telemetry` | `telemetry` (TimescaleDB) | Leituras, excursões, `NO_SIGNAL`, divergência |
| `audit` | Go | `services/go/cmd/audit` | `audit` | Trilha encadeada por SHA-256, `GET /verify` |
| `bff` | TypeScript / Fastify | `services/bff` | nenhum | API do painel, OIDC, perfis, SSE |
| `web` | Next.js | `services/web` | nenhum | Painel (7 telas) |
| `simulator` | Python | `services/simulator` | nenhum | Sensores e falhas do galpão fictício |

- Tópicos: `telemetry.events.v1`, `inventory.events.v1`, `orders.events.v1`, `audit.actions.v1`, `dlq.v1`.
- Portas no host: web `127.0.0.1:3000`, bff `127.0.0.1:4000`, Keycloak `127.0.0.1:8180`.

# 0002. Orçamento de memória

- Data: 2026-12-23 (Etapa 0)
- Situação: aceita. Os valores são estimativas, a ser confirmadas com `docker stats` em cada etapa.

## Contexto

A máquina tem 8 GB de RAM e a VM do Docker tem 4 GB (3916 MiB medidos). A soma dos limites de memória do compose não pode passar de 3 GB (3072 MiB), com limite em cada contêiner.

## Decisão

O teto de 3072 MiB vale para a **soma de todos os contêineres declarados, com todos os profiles ligados**, inclusive observabilidade, testes e carga. Assim, nenhuma combinação de profiles estoura o teto.

| Contêiner | Profile | Limite (MiB) | Como o processo respeita o limite |
| --- | --- | --- | --- |
| redpanda | padrão | 448 | `--smp 1 --memory 320M --reserve-memory 0M --overprovisioned --mode dev-container` |
| postgres | padrão | 320 | `shared_buffers=64MB`, `work_mem=2MB`, `max_connections=60` |
| mosquitto | padrão | 32 | |
| keycloak | padrão | 640 | Heap limitado (`-Xms64m -Xmx320m`); medição na Etapa 1 |
| inventory | padrão | 160 | GC de estação de trabalho, `GCHeapHardLimit`, filas da librdkafka reduzidas |
| orders | padrão | 160 | Mesmo ajuste do inventory |
| telemetry | padrão | 64 | `GOMEMLIMIT=48MiB` |
| audit | padrão | 48 | `GOMEMLIMIT=36MiB` |
| bff | padrão | 128 | `--max-old-space-size=80` |
| web | padrão | 160 | Build standalone do Next, `--max-old-space-size=96` |
| simulator | padrão | 64 | |
| migrate (dbmate, roda e sai) | padrão | 32 | |
| kafka-init (cria tópicos, roda e sai) | padrão | 64 | |
| **Subtotal padrão** | | **2320** | |
| prometheus | `obs` | 160 | Retenção curta |
| grafana | `obs` | 128 | |
| acceptance (pytest) | `test` | 128 | |
| carga MQTT | `load` | 128 | Etapa 7 |
| **Total com todos os profiles** | | **2864** | Margem de 208 MiB |

- A partir da Etapa 1, um script soma os limites (`docker compose --profile '*' config`) e falha se passar de 3072 MiB. Ele roda no `test.sh` e no CI.
- As imagens são construídas uma de cada vez (`COMPOSE_PARALLEL_LIMIT=1`) e **antes** de subir a pilha, porque o build do Next.js e do .NET usa memória da VM fora dos limites do compose.
- Se o Keycloak não couber em 640 MiB, primeiro proponho um provedor OIDC mais leve, com números medidos, e só troco depois do seu ok.

## Medições

| Data | Etapa | Total em uso | Soma dos limites (todos os profiles) | Por contêiner (`docker stats`, MiB) |
| --- | --- | --- | --- | --- |
| 2026-12-23 | 1 | 714 MiB | 1632 MiB | keycloak 497, redpanda 111, postgres 103, mosquitto 3 |
| 2026-12-23 | 2 | 869 MiB | 1792 MiB | keycloak 520, redpanda 216, postgres 80, simulator 34, telemetry 13, mosquitto 5 |

## Consequências

- A margem é pequena: qualquer serviço que crescer exige cortar outro ou rever o orçamento.
- A tabela é atualizada com o consumo real medido ao fim de cada etapa (ver `docs/PROGRESSO.md`).

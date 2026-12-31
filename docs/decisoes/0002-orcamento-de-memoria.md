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
| inventory | padrão | 192 | GC de estação de trabalho, `GCHeapHardLimit=48MiB`, `GCConserveMemory=7`, filas da librdkafka reduzidas (revisto na Etapa 3, ver abaixo) |
| orders | padrão | 192 | Mesmo ajuste do inventory |
| telemetry | padrão | 64 | `GOMEMLIMIT=48MiB` |
| audit | padrão | 48 | `GOMEMLIMIT=36MiB` |
| yard | padrão | 48 | `GOMEMLIMIT=36MiB` (Etapa 9, ver abaixo) |
| alerts | padrão | 48 | `GOMEMLIMIT=36MiB` (Etapa 9, ver abaixo) |
| bff | padrão | 160 | `--max-old-space-size=80` (revisto na Etapa 5, ver abaixo) |
| web | padrão | 160 | Build standalone do Next, `--max-old-space-size=96` |
| simulator | padrão | 64 | |
| db-init (cria bancos e papéis que faltam, roda e sai) | padrão | 32 | Etapa 9 |
| migrate (dbmate, roda e sai) | padrão | 32 | |
| kafka-init (cria tópicos, roda e sai) | padrão | 64 | |
| **Subtotal padrão** | | **2544** | |
| prometheus | `obs` | 160 | Retenção curta |
| grafana | `obs` | 128 | |
| tests (pytest) | `test` | 192 | Revisto na Etapa 5, ver abaixo |
| carga MQTT | `load` | 128 | Etapa 7 |
| **Total com todos os profiles** | | **3152** | Passa do teto em 80 MiB: `obs` (288) e `load` (128) ainda não existem no compose e entram com limite revisto. Hoje a soma declarada é de 2736 MiB |

- A partir da Etapa 1, um script soma os limites (`docker compose --profile '*' config`) e falha se passar de 3072 MiB. Ele roda no `test.sh` e no CI.
- As imagens são construídas uma de cada vez (`COMPOSE_PARALLEL_LIMIT=1`) e **antes** de subir a pilha, porque o build do Next.js e do .NET usa memória da VM fora dos limites do compose.
- Se o Keycloak não couber em 640 MiB, a alternativa é um provedor OIDC mais leve, escolhido com números medidos.

### Revisão na Etapa 3: serviços .NET com 192 MiB

Medido no `inventory` recém-iniciado, pelo `memory.stat` do cgroup do contêiner:
- memória anônima: 90 MiB (heap do GC, código compilado pelo JIT e memória nativa da librdkafka e do gRPC);
- DLLs mapeadas: 41 MiB;
- memória compartilhada: 21 MiB, do mapeamento duplo do JIT (W^X);
- pico: 139 MiB, antes de qualquer carga.

Com 160 MiB, a folga não bastaria para os 100 pedidos simultâneos do teste de aceite 5.

A alternativa mais barata seria desligar o W^X (`DOTNET_EnableWriteXorExecute=0`), mas isso tira uma proteção de segurança. A escolha foi subir `inventory` e `orders` para 192 MiB cada, e o total continua abaixo do teto.

### Revisão na Etapa 5: contêiner de testes com 192 MiB

Com os 7 testes da trilha de auditoria, o processo único do pytest que roda todos os arquivos de aceite passou de 128 MiB e foi encerrado em `test_telemetry.py`, sem mensagem de erro. Esse arquivo sozinho passou (8 testes em 259 s, com pico de 83 MiB). O limite do contêiner de testes subiu para 192 MiB.

### Revisão na Etapa 5: BFF com 160 MiB

Com o produtor Kafka, o consumidor dos eventos ao vivo e o cliente OIDC, o `bff` ficou entre 102 e 104 MiB de 128 depois da carga dos testes, com pico de 137 MiB na partida, e voltou a 57 a 58 MiB em repouso. Com 128 MiB, a folga não bastaria para um pico na partida com o heap cheio. O limite subiu para 160 MiB.

### Revisão na Etapa 9: pátio e criação dos bancos

O `yard` entra com 48 MiB, o mesmo limite da auditoria, e o `db-init`, que roda e sai, com 32 MiB. A soma declarada no compose vai de 2608 para 2688 MiB. O limite do navegador da cena baixou de 736 para 688 MiB para caber junto: o pico medido dele é de 389 MiB.

### Revisão na Etapa 9: central de alertas

O `alerts` entra com 48 MiB, e a soma declarada vai de 2688 para 2736 MiB. O limite do navegador da cena baixa de 688 para 640 MiB, ainda bem acima do pico medido de 389 MiB.

### Navegador da cena completa (`scripts/demo.sh`)

O aceite 1 roda num Chromium de verdade, num contêiner iniciado pelo `scripts/demo.sh` (fora do compose), com limite de 640 MiB. Ele roda só com a pilha padrão no ar, sem os profiles `test`, `obs` e `load`. Os contêineres da pilha padrão que ficam no ar somam 2416 MiB de limite, e com o navegador a soma vai a 3056 MiB, abaixo do teto. O pico medido foi de 389 MiB, com `docker stats` a cada 3 s durante a cena inteira (27 amostras, 2026-12-23).

### Kubernetes do Docker Desktop

Ligado, o Kubernetes do Docker Desktop roda na mesma VM, fora dos limites do compose. Com o nó recém-criado, o plano de controle usava cerca de 430 MiB (`docker stats`, 2026-12-23). Os maiores eram o kube-apiserver (190 MiB), o CoreDNS (74 MiB), o kube-proxy (60 MiB), o controller-manager (45 MiB) e o etcd (34 MiB). Por isso, a pilha do compose e a instalação pelo chart Helm não rodam ao mesmo tempo: a validação no Kubernetes local (Etapa 8) é feita com o compose parado.

## Medições

| Data | Etapa | Total em uso | Soma dos limites (todos os profiles) | Por contêiner (`docker stats`, MiB) |
| --- | --- | --- | --- | --- |
| 2026-12-23 | 1 | 714 MiB | 1632 MiB | keycloak 497, redpanda 111, postgres 103, mosquitto 3 |
| 2026-12-23 | 2 | 869 MiB | 1792 MiB | keycloak 520, redpanda 216, postgres 80, simulator 34, telemetry 13, mosquitto 5 |
| 2026-12-23 | 3 | 1031 MiB | 1984 MiB | keycloak 527, redpanda 241, inventory 115, postgres 93, simulator 37, telemetry 13, mosquitto 5 |
| 2026-12-23 | 4 | 1098 MiB | 2176 MiB | keycloak 511, redpanda 170, orders 133, inventory 116, postgres 110, simulator 44, telemetry 9, mosquitto 6 |
| 2026-12-23 | 5 (auditoria) | 1109 MiB | 2288 MiB | keycloak 513, orders 146, redpanda 128, postgres 123, inventory 116, simulator 43, audit 23, telemetry 12, mosquitto 4 |
| 2026-12-23 | 5 (BFF) e 6 (painel) | 1346 MiB | 2608 MiB | keycloak 543, redpanda 165, orders 160, inventory 133, postgres 123, bff 88, web 63, simulator 36, audit 21, telemetry 11, mosquitto 4 |
| 2026-12-31 | 9 (pátio) | 1385 MiB | 2688 MiB | keycloak 539, redpanda 186, postgres 146, orders 128, inventory 112, bff 97, web 81, simulator 46, audit 18, yard 14, telemetry 14, mosquitto 5 |
| 2026-12-31 | 9 (central de alertas) | 1451 MiB | 2736 MiB | keycloak 554, redpanda 203, postgres 173, orders 153, inventory 114, bff 78, web 71, simulator 40, audit 21, alerts 16, yard 13, telemetry 11, mosquitto 4 |

## Consequências

- A margem é pequena: qualquer serviço que crescer exige cortar outro ou rever o orçamento.
- A tabela é atualizada com o consumo real medido ao fim de cada etapa (ver `docs/PROGRESSO.md`).

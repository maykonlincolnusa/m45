# Plano da Fase 1: núcleo do galpão + farma

Escrito na Etapa 0 (2026-12-23). Visão geral no [README](../README.md), andamento em [PROGRESSO.md](PROGRESSO.md) e escolhas em [decisoes/](decisoes/).

## 1. Premissas

- Demonstração técnica com dados simulados. Nada sugere cliente real, uso em produção ou certificação.
- **Uma instalação por empresa, não SaaS** ([0004](decisoes/0004-escopo-depositante-e-nucleo-neutro.md)).
- **Depositante** (dono do estoque) no modelo desde já, para servir tanto a marketplaces e operadores logísticos quanto a empresas menores.
- **Núcleo neutro, cena farma:** condição de armazenagem, perfil de telemetria da zona e motivo de bloqueio ficam em dados configuráveis.
- Roteiro: 1 farma (agora), 2 química, 3 e-commerce/frota/planejamento, 4 energia/indústria/automação, a última ([decisão 0004](decisoes/0004-escopo-depositante-e-nucleo-neutro.md)). As fases são construídas em ordem; cada uma só começa com os testes da anterior passando.

## 2. Ambiente verificado

| Item | Medido | Requisito |
| --- | --- | --- |
| Máquina | Apple A18 Pro, 6 núcleos, arm64, macOS 27.2.1 | Apple Silicon |
| RAM física | 8 GiB | 8 GB |
| Disco livre | 35 GiB | ≥ 15 GiB |
| Docker | Engine 29.8.2, Compose v5.5.1, Buildx v0.37.2, Docker Desktop 4.94.0 | Docker |
| VM do Docker | aarch64, 3916 MiB, 6 CPUs, swap 1 GiB, cgroup v2 | 4 GB |
| Git / bash | 2.54.0 / 3.2.57 | Git / bash 3.2 |
| Portas 3000, 4000, 8180 | livres | livres |

A saída completa de `scripts/check-env.sh` está em [PROGRESSO.md](PROGRESSO.md).

### Configuração recomendada do Docker Desktop

Em **Settings → Resources → Advanced**:

- **Memory: 4 GB.** Já está em 3,9 GB, que é o padrão desta máquina; não precisa mexer.
- **Swap: 1 GB.** Já está.
- **CPUs: 6.** Ajuda nos builds; pode baixar para 4 se o Mac ficar lento.
- **Disk usage limit:** pelo menos 64 GB.

Em **Settings → General**:

- **Desligar "Use Rosetta for x86_64/amd64 emulation on Apple Silicon".** Assim nenhuma imagem amd64 roda emulada sem ninguém perceber. O `up.sh` também confere a arquitetura de cada imagem.
- **Resource Saver ligado**, para a VM parar quando ficar ociosa.

Com 4 GB na VM, sobram cerca de 4 GB para o macOS e os aplicativos. Durante os builds, feche os aplicativos pesados.

## 3. Versões

Lista completa, exceções e fontes em [0001](decisoes/0001-versoes.md). Resumo:

| Pilha | Versão |
| --- | --- |
| .NET | 10.0.16 (SDK 10.0.405) |
| Go | 1.27.5 |
| Node.js | 26.15.1 LTS |
| Python | 3.15.3 |
| Next.js / React | 16.5.3 / 19.3.1 |
| Fastify | 5.12.10 |
| PostgreSQL + TimescaleDB | 18 + 2.24.0 `-oss` (paridade com a Azure) |
| Redpanda | v26.3.2 |
| Mosquitto | 2.1.4 |
| Keycloak | 26.8.4 |

## 4. Memória e portas

- O orçamento de 2320 MiB no profile padrão e 2864 MiB com todos os profiles está detalhado em [0002](decisoes/0002-orcamento-de-memoria.md).
- Portas no host, todas em `127.0.0.1`: web `3000`, bff `4000`, Keycloak `8180`. Nenhuma outra porta é exposta.
- **Ponto em aberto (Etapa 7):** o Grafana do profile `obs` precisaria de uma porta. A proposta é `127.0.0.1:3001`, só com o profile ligado, como exceção registrada. A alternativa é ficar sem porta e abrir só por túnel do Docker.

## 5. Arquitetura

```mermaid
flowchart LR
  SIM[simulator] -- MQTT --> MQ[(Mosquitto)]
  MQ --> TEL[telemetry]
  TEL -- telemetry.events.v1 --> K[(Redpanda)]
  K --> INV[inventory]
  INV -- inventory.events.v1 --> K
  K --> ORD[orders]
  ORD -- gRPC: confirmar saída --> INV
  ORD -- orders.events.v1 --> K
  K --> AUD[audit]
  K --> BFF[bff]
  BFF -- audit.actions.v1 --> K
  BFF -- HTTP interno --> INV & ORD & TEL & AUD & SIM
  BFF -- SSE --> WEB[web]
  WEB -. OIDC .-> KC[Keycloak]
  BFF -. valida token .-> KC
```

Cada serviço tem o próprio banco no mesmo servidor PostgreSQL ([0003](decisoes/0003-postgres-servidor-unico.md)). Falhas de processamento vão para `dlq.v1`.

O caminho da cena, resumido:

1. A telemetria abre a excursão e grava o evento no outbox, na mesma transação. O `correlationid` nasce aqui.
2. O inventory consome o evento e coloca em quarentena o saldo da zona.
3. O orders bloqueia os pedidos afetados.
4. O audit encadeia tudo.
5. O BFF repassa por SSE e a qualidade decide pelo painel.

## 6. Árvore de pastas da Fase 1

Só o que a Fase 1 usa. As pastas surgem na etapa indicada.

```text
.
├── README.md
├── compose.yaml                       (Etapa 1)
├── .env.example                       (Etapa 1; o .env é gerado por script e fica fora do Git)
├── .github/workflows/ci.yml           (Etapa 1)
├── contracts/
│   ├── events/                        envelope CloudEvents + um JSON Schema por tipo de evento
│   │   └── examples/                  exemplos válidos, usados nos testes de contrato
│   └── proto/torre/inventory/v1/      gRPC de confirmação de saída (orders → inventory)
├── infra/
│   ├── postgres/                      imagem derivada (sem root, endurecida) + bancos, papéis e permissões
│   ├── redpanda/                      criação dos 5 tópicos
│   ├── mosquitto/                     configuração e ACL (senhas geradas por script)
│   ├── keycloak/                      realm importado por arquivo
│   └── observability/                 Prometheus e Grafana (profile obs, Etapa 7)
├── seed/                              galpão fictício: depositantes, zonas, sensores, docas, produtos, lotes, pedidos
├── services/
│   ├── dotnet/
│   │   ├── Torre.sln
│   │   ├── Directory.Packages.props
│   │   ├── src/Torre.Messaging/       outbox, consumidor idempotente, DLQ, CloudEvents, saúde
│   │   ├── src/Torre.Inventory/       + db/migrations/ + Dockerfile
│   │   ├── src/Torre.Orders/          + db/migrations/ + Dockerfile
│   │   └── tests/
│   ├── go/
│   │   ├── go.mod
│   │   ├── cmd/telemetry/             + Dockerfile
│   │   ├── cmd/audit/                 + Dockerfile
│   │   ├── internal/                  eventos, outbox, kafka, saúde, excursão, cadeia de hash
│   │   └── db/migrations/{telemetry,audit}/
│   ├── bff/                           Fastify (src/, test/, Dockerfile)
│   ├── web/                           Next.js (app/, components/, Dockerfile)
│   └── simulator/                     Python (simulator/, tests/, Dockerfile)
├── tests/
│   ├── Dockerfile, requirements.*     executor pytest (sem root, somente leitura)
│   ├── base/                          contratos, seed e infraestrutura (Etapa 1)
│   └── acceptance/                    os 12 testes de aceite (a partir da Etapa 2)
├── deploy/                            (Etapa 8, [0014](decisoes/0014-nuvem-portavel-kubernetes-e-terraform.md))
│   ├── helm/torre/                    chart único + values-aks/eks/gke/oke.yaml
│   └── terraform/                     modules/{aks,eks,gke,oke} + envs/<provedor>
├── scripts/                           check-env check-compose gen-env up down test reset demo (+ lib.sh)
└── docs/
    ├── PROGRESSO.md
    ├── plano-fase-1.md
    ├── ameacas.md                     (rascunho na Etapa 1, completo na 7)
    ├── arquitetura.md                 (Etapa 7)
    └── decisoes/
```

## 7. Testes

Estratégia em [0006](decisoes/0006-testes-em-conteiner.md), incluindo a etapa em que cada um dos 12 testes de aceite fica automatizado. Testes de segurança contra vazamento de dados, com marcador próprio e crescendo a cada etapa: [0015](decisoes/0015-testes-de-seguranca.md).

## 8. Riscos conhecidos

| Risco | O que faço |
| --- | --- |
| Keycloak não caber em 640 MiB | Medir na Etapa 1. Se não couber, proponho um OIDC mais leve com números, antes de trocar |
| Build do Next.js ou do .NET estourar a VM com a pilha ligada | Build sequencial e antes do `up`. Se mesmo assim estourar, mostro o erro e proponho build no CI |
| TypeScript 7 + Next 16.5 (checagem de tipos experimental) | Testar na Etapa 6; reserva: TypeScript 6.0.3 no painel |
| TimescaleDB local (2.24.0) mais antigo que o último (2.32.3) | Paridade com serviço gerenciado; revisar na Etapa 8 ([0014](decisoes/0014-nuvem-portavel-kubernetes-e-terraform.md)) |
| `@platformatic/kafka` ser mais novo que as alternativas | Testes de contrato e de reentrega; reserva: `@confluentinc/kafka-javascript` |
| Extensão MQTT do k6 desatualizada | Etapa 7: testar; reserva: gerador de carga em Go |
| Margem de memória de só 208 MiB | Medir em toda etapa; qualquer estouro é discutido antes de mexer no teto |

## 9. Entrega final

- Repositório público com CI (gitleaks, Trivy, build e testes) a cada push.
- Vídeo de demonstração da cena completa, gerado a partir do `demo.sh`: roteiro de narração e, se couber na memória, gravação automática do painel. O vídeo entra no README.
- O vídeo segue as regras do repositório: faixa "demonstração com dados simulados", nenhum nome ou marca real e nenhum número de desempenho sem medição.

## 10. Dado público real (decidido em [0009](decisoes/0009-dados-publicos-reais.md))

Usar API pública para trazer números reais onde isso não fere as regras:
- **pode ser real:** temperatura externa do Rio, como influência térmica no simulador, e cidades reais como destino dos pedidos;
- **não pode ser real:** marcas, laboratórios, empresas e CNPJ;
- **continuam simulados:** os sensores internos.

Exige cache, dado de reserva (sem internet a demonstração continua funcionando) e checagem da licença da API, inclusive para uso comercial.

## 11. Etapa 2 (Telemetria), como planejada

1. Simulador em Python: 6 sensores publicando no MQTT, cada um com a própria credencial, e os cenários `normal`, `cooling-failure CF-01`, `sensor-offline`, `sensor-drift` e `door-open`.
2. Serviço de telemetria em Go:
   - consumo MQTT e hypertable com `time_bucket`;
   - abertura e encerramento de excursão;
   - `NO_SIGNAL`, divergência e calibração vencida;
   - leituras duplicadas, atrasadas e fora de ordem;
   - outbox transacional para `telemetry.events.v1`.
3. Migrações com o `dbmate` (contêiner `migrate`).
4. Testes de aceite 2 e 3.

Pronto quando `cooling-failure` abrir uma excursão e `door-open` não abrir.

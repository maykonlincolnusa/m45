<div align="center">

<h1>M45</h1>

<p><strong>TORRE: torre de controle para operações logísticas</strong><br>
Pátio e docas, estoque, pedidos, sensores e auditoria num único fluxo de eventos.</p>

[![ci](https://github.com/maykonlincolnusa/m45/actions/workflows/ci.yml/badge.svg)](https://github.com/maykonlincolnusa/m45/actions/workflows/ci.yml)
[![codeql](https://github.com/maykonlincolnusa/m45/actions/workflows/codeql.yml/badge.svg)](https://github.com/maykonlincolnusa/m45/actions/workflows/codeql.yml)
![licença](https://img.shields.io/badge/licen%C3%A7a-todos%20os%20direitos%20reservados-555)
![dados](https://img.shields.io/badge/dados-simulados-b58900)

![Go](https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white)
![.NET](https://img.shields.io/badge/.NET-10-512BD4?logo=dotnet&logoColor=white)
![TypeScript](https://img.shields.io/badge/TypeScript-Fastify-3178C6?logo=typescript&logoColor=white)
![Next.js](https://img.shields.io/badge/Next.js-16-000000?logo=nextdotjs&logoColor=white)
![Python](https://img.shields.io/badge/Python-3.15-3776AB?logo=python&logoColor=white)
![Keras](https://img.shields.io/badge/Keras-3.16-D00000?logo=keras&logoColor=white)
![PostgreSQL](https://img.shields.io/badge/PostgreSQL-18%20%2B%20TimescaleDB-4169E1?logo=postgresql&logoColor=white)
![Kafka](https://img.shields.io/badge/Kafka%20API-Redpanda-231F20?logo=apachekafka&logoColor=white)
![Keycloak](https://img.shields.io/badge/OIDC-Keycloak-4D4D4D?logo=keycloak&logoColor=white)

</div>

![A Torre durante uma excursão na câmara fria CF-01: o fluxo do incidente e, no topo da fila, o que resolver primeiro](docs/imagens/torre-o-que-resolver.png)

> **Demonstração técnica com dados simulados.** O galpão, os sensores, os produtos e os pedidos são fictícios, e o painel avisa isso. Nenhum nome corresponde a empresa, marca ou pessoa real. O projeto não está em uso por nenhuma empresa e não tem certificação regulatória. As faixas e os tempos das zonas são parâmetros de demonstração, não limites regulatórios.

## Em 1 minuto

**Galpões, portos, transportadoras, distribuidoras e indústrias** usam o mesmo núcleo. São duas cenas, as duas com dados simulados:

- **Caminhão parado custa dinheiro.** Pela lei, depois de 5 horas de espera o transportador tem direito a R$ 2,50 por tonelada e por hora. A TORRE conta o tempo de cada caminhão desde a portaria, mostra quanto a espera já custou, avisa antes do limite e sugere qual caminhão deve ocupar a doca livre. O gestor aprova ou recusa.
- **Câmara fria que esquenta.** A TORRE abre a excursão depois do tempo configurado fora da faixa, coloca em quarentena os lotes da câmara e bloqueia os pedidos que usam esses lotes, sem passo manual. A qualidade decide lote a lote, com justificativa.

As duas se encontram: se o pedido do caminhão está bloqueado, a TORRE não dá doca para ele até a carga ser liberada. Cada passo fica numa trilha de auditoria encadeada por SHA-256, em que a adulteração é detectada no registro exato.

| Do evento à decisão | |
| --- | --- |
| **Aviso antes do prejuízo** | O alerta sai enquanto ainda dá tempo de encostar e terminar dentro do limite |
| **Um caminhão por doca** | Quem garante é o banco: duas pessoas mandando dois caminhões para a mesma doca ao mesmo tempo, só uma consegue |
| **Sem passo manual** | Sensor → excursão → quarentena → pedido retido, em segundos, por eventos com contrato |
| **Ninguém expede lote bloqueado** | Quarentena e expedição disputando o mesmo saldo 100 vezes: nenhuma unidade bloqueada sai, e o saldo nunca fica negativo |
| **Decisão humana rastreável** | Só a qualidade libera ou reprova, sempre com justificativa, nome e horário |
| **O que resolver primeiro** | Uma fila única com os problemas de todos os domínios, na ordem da perda; sem dono no prazo, sobe para a gestão |
| **Silêncio não é boa notícia** | Serviço parado e trilha adulterada viram alerta sozinhos; o relatório diz também o que não foi conferido |
| **Adulteração detectável** | Trilha encadeada por SHA-256; `GET /verify` aponta o registro exato alterado |
| **Alerta antecipado (Keras)** | Em dados sintéticos, o modelo reconhece a falha de refrigeração com mediana de 36 s antes da regra |
| **Segurança testada a cada execução** | 70 testes de vazamento: portas, rotas, tokens forjados, entradas hostis, logs e cabeçalhos |
| **Uma instalação por empresa** | A pilha inteira roda num notebook com 4 GB para o Docker; cada empresa recebe o próprio ambiente |

### As telas

| | |
| --- | --- |
| ![Temperatura por frente da operação, com o que está em risco em cada câmara](docs/imagens/torre-excursao-aberta.png) | ![Relatório de falhas por domínio](docs/imagens/relatorio.png) |
| **Temperatura:** o que está em risco em cada câmara e em cada frente | **Relatório:** as falhas por domínio, e o que não foi conferido |
| ![Gráfico da zona com a faixa permitida e o período fora da faixa](docs/imagens/zona-grafico.png) | ![Fila da qualidade com os lotes em quarentena](docs/imagens/qualidade.png) |
| **Zona:** a faixa permitida e o período fora da faixa | **Qualidade:** a equipe libera ou reprova, sempre com justificativa |
| ![Linha do tempo da excursão, do sensor à decisão](docs/imagens/linha-do-tempo.png) | ![Modo TV: a tela da parede, só leitura e sem login](docs/imagens/modo-tv.png) |
| **Linha do tempo:** do sensor à decisão, com quem fez o quê e quando | **Modo TV:** a tela da parede, só leitura e sem login |
| ![Verificação da trilha de auditoria: cadeia íntegra](docs/imagens/auditoria-cadeia-integra.png) | ![Cena da demonstração: o modelo alerta antes da regra abrir a excursão](ml/results/cena-da-demonstracao.png) |
| **Auditoria:** a cadeia inteira conferida em um clique | **Alerta antecipado:** o modelo Keras avisa antes da regra |

As imagens são do painel de verdade, capturadas pela própria cena automática (`scripts/demo.sh --screenshots`) num Chromium em contêiner.

### Rodar em 3 comandos

Só precisa de Docker e Git; todo o resto roda em contêiner.

```bash
git clone https://github.com/maykonlincolnusa/m45.git && cd m45
scripts/up.sh      # gera segredos aleatórios, constrói as imagens e sobe a pilha
scripts/demo.sh    # a cena completa num navegador, passo a passo, com horário
```

Depois: o painel fica em <http://localhost:3000> (os usuários de demonstração e as senhas ficam no `.env` gerado) e o modo TV em <http://localhost:3000/tv>.

<details>
<summary><strong>Summary in English</strong></summary>

M45 is the project behind TORRE, a control tower for logistics operations, built as a technical demonstration with simulated data. One core (yard and docks, sensors, lot-level inventory, orders, rules and an audit trail on a single event stream) serves warehouses, ports, carriers, distributors and industry.

Two scenes are demonstrated. In the yard, every truck has a waiting clock under the Brazilian free-time rule (five hours, then a charge per tonne and hour): TORRE warns before the limit, shows what the wait already cost and suggests which truck should take the free dock; a person approves. In the cold chain, a cold room warms up; telemetry opens an excursion after the configured time out of range; inventory quarantines every lot in the zone; orders using those lots are blocked before shipping; the manager watches it live; quality releases or rejects each lot with a justification; and a SHA-256 hash-chained audit trail makes tampering detectable at the exact record.

- **Services:** Go (yard, telemetry, alerts, audit), C# / .NET 10 (inventory, orders), TypeScript / Fastify (panel API), Next.js (panel), Python (sensor simulator), Keras (early-warning model study).
- **Infrastructure:** PostgreSQL with TimescaleDB, Redpanda (Kafka API), Mosquitto (MQTT), Keycloak (OIDC).
- **Patterns:** CloudEvents with JSON Schema contracts, transactional outbox, idempotent consumers, dead-letter queue, gRPC between orders and inventory, server-side roles, live updates over SSE.
- **Runs on a laptop:** the whole stack fits in 4 GB for Docker; every build and test runs in containers; CI runs on GitHub Actions with Trivy, gitleaks and CodeQL.
- **Status:** see [Situação atual](#situação-atual). No cloud resource has been created.

Everything is fictitious: no real company, brand, customer, production use or regulatory certification is implied.

</details>

## Sumário

- [Em 1 minuto](#em-1-minuto)
- [O problema](#o-problema)
- [Uma plataforma, várias frentes operacionais](#uma-plataforma-várias-frentes-operacionais)
- [A cena demonstrada](#a-cena-demonstrada)
- [Situação atual](#situação-atual)
- [Arquitetura](#arquitetura)
- [Como rodar](#como-rodar)
- [Testes](#testes)
- [Medições](#medições)
- [Modelo de alerta antecipado](#modelo-de-alerta-antecipado-keras-e-tensorboard)
- [Segurança](#segurança)
- [Dados públicos reais](#dados-públicos-reais)
- [Estrutura do repositório](#estrutura-do-repositório)
- [Documentação](#documentação)
- [Roteiro](#roteiro)

## O problema

Na armazenagem refrigerada, um produto que passa tempo demais fora da faixa de temperatura pode ficar comprometido. Em muitos galpões, porém, o alarme de temperatura e o sistema de estoque não se falam. O alarme toca, mas o lote continua disponível para separação até alguém bloqueá-lo à mão. Nesse intervalo, o produto pode ser expedido.

A TORRE liga as duas pontas. A leitura do sensor vira excursão, a excursão vira quarentena, e a quarentena bloqueia o pedido. Tudo acontece sem passo manual no meio, com rastreabilidade de ponta a ponta. Só a liberação do lote é humana: a equipe da qualidade decide, com justificativa, e a decisão fica registrada.

## Uma plataforma, várias frentes operacionais

A TORRE não tem um sistema por segmento: não existe um serviço de química, outro de e-commerce e outro de energia. Os serviços são divididos por **capacidade**. Cada frente operacional combina as mesmas capacidades com a própria configuração, como faixa de temperatura da zona, condição de armazenagem do produto, motivo de bloqueio e regras.

| Capacidade | Situação | Uso nas frentes |
| --- | --- | --- |
| Pátio e docas: tempo de espera e custo por caminhão, sugestão de doca, uma doca por caminhão | No ar | Galpões, portos, transportadoras, distribuidoras e indústrias |
| Telemetria de zonas e sensores: faixa, tempo fora da faixa, sensor sem sinal, divergência | No ar | Câmara fria de farma e alimentos, qualquer área com condição controlada |
| Estoque por lote, validade, posição e depositante, com quarentena | No ar | Galpão próprio, operador logístico, sellers de marketplace |
| Pedidos: reserva FEFO, bloqueio, reatendimento e expedição | No ar | Expedição de qualquer frente, inclusive entrega de e-commerce |
| Central de alertas: fila única por prioridade, etapa mais lenta que o normal, serviço parado, relatório de falhas por domínio | No ar | Todas as frentes |
| Trilha de auditoria encadeada por hash | No ar | Toda decisão humana e todo evento de todas as frentes |
| Motor de regras de compatibilidade de armazenagem, leitura de ficha de segurança | Planejada (Fase 2) | Produtos químicos |
| Canais de venda, frota, previsão de demanda e cruzamento de dados | Planejada (Fase 3) | E-commerce e entrega; a previsão serve a qualquer estoque |
| Leitura de equipamentos (somente leitura) e detecção de comportamento anormal | Planejada (Fase 4) | Energia, indústria e automação |

Cada empresa recebe a própria instalação, com a configuração da sua operação ([0004](docs/decisoes/0004-escopo-depositante-e-nucleo-neutro.md)).

## A cena demonstrada

**No pátio** ([0023](docs/decisoes/0023-patio-e-docas.md)):

1. O caminhão passa na **portaria** e o relógio da espera começa, com a regra em vigor naquele dia.
2. A tela mostra o tempo, o limite de 5 horas e o **custo estimado**, nas duas leituras possíveis da lei.
3. Antes do último momento para encostar e terminar no prazo, sai o **alerta**.
4. Quando uma doca fica livre, a TORRE **sugere** o caminhão que mais perde se esperar outra hora. Carga refrigerada só vai para doca refrigerada, e caminhão com pedido bloqueado não recebe doca.
5. Uma pessoa **aprova ou recusa**. A recusa pede o motivo.
6. O leitor da doca registra o encosto e o fim da operação, e o relógio para na liberação.
7. Cada passo fica na **trilha de auditoria**, com quem fez e quando.

Um segundo na demonstração vale três minutos no pátio, e isso aparece na tela. A regra e os valores são os reais; caminhões, transportadoras e chegadas são fictícios. O cálculo é uma estimativa, não uma cobrança nem um parecer jurídico.

**Na câmara fria:**

1. A câmara fria **CF-01** começa a esquentar.
2. A telemetria abre uma **excursão** quando a zona passa do tempo configurado fora da faixa. Um pico curto, como uma porta aberta, não abre excursão.
3. O estoque coloca em **quarentena** todo o saldo da zona, de qualquer depositante.
4. Os **pedidos** que usam esses lotes ficam bloqueados. Nenhuma unidade bloqueada é expedida, e o saldo nunca fica negativo.
5. O gestor acompanha tudo **ao vivo** no painel.
6. A **qualidade** libera ou rejeita cada lote, sempre com justificativa. O fim da excursão, sozinho, não libera nada.
7. A **trilha de auditoria** é encadeada por hash: alterar um registro antigo é detectado, e o registro adulterado é apontado.

Um único `correlationid`, criado na abertura da excursão, acompanha todos os eventos da cena.

## Situação atual

A Fase 1 (núcleo do galpão + cadeia fria farma) é construída em etapas. Cada etapa termina com os testes passando, o resultado registrado em [docs/PROGRESSO.md](docs/PROGRESSO.md) e o CI verde.

| Etapa | Conteúdo | Situação |
| --- | --- | --- |
| 0 | Verificação do ambiente e plano | Concluída |
| 1 | Base: PostgreSQL, Redpanda, Mosquitto, Keycloak, contratos de eventos, seed, scripts e CI | Concluída |
| 2 | Telemetria (Go) e simulador de sensores (Python) | Concluída |
| 3 | Estoque (.NET): lotes, saldos, quarentena e baixa por gRPC | Concluída |
| 4 | Pedidos (.NET): reserva FEFO, separação, bloqueio, reatendimento e saída por gRPC | Concluída |
| 5 | Auditoria encadeada (Go) e BFF (Fastify) | Concluída |
| 6 | Painel (Next.js) e roteiro da cena completa | Concluída |
| 7 | Endurecimento, teste de carga e documentação final | Em andamento: teste de carga feito |
| 8 | Nuvem portável: Kubernetes (Helm) e Terraform para Azure, AWS, Google Cloud e Oracle Cloud | Planejada; nenhum recurso em nuvem foi criado |
| 9 | Logística: pátio, docas e tempo de espera dos caminhões | Pátio e central de alertas no ar; indústria, distribuição e financeiro a seguir |

**O que já funciona:**
- os leitores simulados da portaria e das docas publicam por MQTT, cada um com a própria credencial;
- o pátio conta a espera de cada caminhão, calcula o custo, avisa antes do limite e sugere a doca;
- a central de alertas junta os problemas de todos os domínios numa fila só, com quem está cuidando, e confere sozinha os serviços e a trilha;
- os sensores simulados publicam por MQTT;
- a telemetria grava as leituras e abre e encerra excursões;
- a telemetria detecta sensor sem sinal e divergência entre sensores;
- o estoque coloca em quarentena todo o saldo da zona quando a excursão abre;
- a qualidade libera ou reprova cada lote, com justificativa e o próprio token;
- os pedidos reservam por FEFO, são bloqueados pela quarentena e saem com baixa no estoque por gRPC;
- a trilha de auditoria grava cada evento de todos os serviços uma única vez, encadeado por SHA-256, e `GET /verify` aponta o registro exato de uma adulteração;
- os eventos são publicados no barramento com contrato validado;
- o painel em <http://localhost:3000> mostra tudo isso ao vivo, com login, perfis conferidos no servidor e cada ação registrada na trilha. Ele tem:
  - a Torre, com o que resolver primeiro, e o relatório de falhas por domínio, com o que é e o que não é conferido;
  - uma tela para cada domínio do incidente: Temperatura, Excursões, Quarentena, Pedidos, Qualidade e Auditoria;
  - na Temperatura, o que está em risco em cada frente: produtos, donos da mercadoria, pedidos, docas e caminhões refrigerados;
  - o fluxo do incidente passo a passo (temperatura, excursão, quarentena, pedidos, qualidade e auditoria), lido do estado atual dos serviços;
  - em cada câmara, um medidor da temperatura contra a faixa e a curva dos últimos 30 minutos com as leituras gravadas;
  - avisos instantâneos quando uma excursão abre, o estoque é bloqueado, um pedido é retido ou a qualidade decide;
  - resumo por situação em Lotes e Pedidos;
- o modo TV em <http://localhost:3000/tv> é a tela da parede: câmaras, temperaturas e contadores, só leitura e sem login;
- o `scripts/demo.sh` faz a cena completa pelas telas do painel, num Chromium de verdade: login do gestor, falha de refrigeração, quarentena, pedidos bloqueados, decisão da qualidade, linha do tempo e verificação da cadeia.

## Arquitetura

```mermaid
flowchart LR
  SIM["simulator<br/>Python"] -- MQTT --> MQ[(Mosquitto)]
  MQ --> TEL["telemetry<br/>Go"]
  TEL -- telemetry.events.v1 --> K[(Redpanda)]
  K --> INV["inventory<br/>.NET"]
  INV -- inventory.events.v1 --> K
  K --> ORD["orders<br/>.NET"]
  ORD -- "gRPC: confirmar saída" --> INV
  ORD -- orders.events.v1 --> K
  MQ --> YARD["yard<br/>Go"]
  YARD -- yard.events.v1 --> K
  K -- situação dos pedidos --> YARD
  K --> ALE["alerts<br/>Go"]
  ALE -- alerts.events.v1 --> K
  ALE -. pergunta se está pronto .-> AUD
  K --> AUD["audit<br/>Go"]
  K --> BFF["bff<br/>Fastify"]
  BFF -- audit.actions.v1 --> K
  BFF -- SSE --> WEB["web<br/>Next.js"]
  WEB -. OIDC .-> KC[Keycloak]
  BFF -. valida token .-> KC
```

| Serviço | Pilha | Responsabilidade | Situação |
| --- | --- | --- | --- |
| `simulator` | Python 3.15 | Operação fictícia: chegada e etapas dos caminhões, leitores, física das câmaras, 6 sensores e falhas sob comando | No ar |
| `yard` | Go 1.27 | Permanência dos caminhões, tempo de espera e custo, sugestão de doca, uma doca por caminhão | No ar |
| `telemetry` | Go 1.27 | Leituras (hypertable TimescaleDB), excursões, `NO_SIGNAL`, divergência, calibração vencida | No ar |
| `inventory` | C# / .NET 10 | Produtos, lotes, posições, movimentações, quarentena; servidor gRPC de baixa | No ar |
| `orders` | C# / .NET 10 | Pedidos, reserva FEFO, separação, bloqueio por quarentena, reatendimento, saída por gRPC | No ar |
| `alerts` | Go 1.27 | Fila única de ocorrências, ordem de prioridade, envio à gestão, etapas lentas, vigia dos serviços, relatório | No ar |
| `audit` | Go 1.27 | Trilha encadeada por SHA-256 (JSON canônico, RFC 8785), linha do tempo por excursão e `GET /verify` | No ar |
| `bff` | TypeScript / Fastify | API do painel: login OIDC com PKCE, perfis conferidos no servidor, toda ação na trilha, eventos ao vivo por SSE | No ar |
| `web` | Next.js 16 (build de produção) | Painel com 13 telas: Torre, Relatório, Temperatura, Zona, Excursões, Linha do tempo, Quarentena, Pedidos, Qualidade, Auditoria, Pátio e docas, Permanência e Lotes; modo TV (`/tv`) | No ar |

**Infraestrutura:**
- PostgreSQL 18 com TimescaleDB 2.24.0 (`-oss`). Há um banco e dois papéis por serviço, e o TimescaleDB só no banco da telemetria.
- Redpanda v26.3.2 como barramento compatível com Kafka, com 7 tópicos fixos.
- Mosquitto 2.1.4 com credencial por sensor, por leitor e para os painéis do pátio.
- Keycloak 26.8.4 com os perfis `operator`, `quality` e `manager`.

### Princípios de projeto

- **Eventos com contrato.** Envelope CloudEvents 1.0, um JSON Schema por tipo de evento em [contracts/events](contracts/events) e gRPC em [contracts/proto](contracts/proto). Os testes de contrato rodam no build de cada serviço.
- **Outbox transacional.** O evento é gravado na mesma transação da mudança no banco: não existe evento sem mudança nem mudança sem evento. Um único publicador por serviço, garantido por trava consultiva no PostgreSQL.
- **Consumo idempotente.** Mensagem repetida produz um único efeito. Mensagem inválida vai para a fila de mensagens mortas (`dlq.v1`), sem travar o consumo.
- **Regra conservadora na telemetria:**
  - qualquer sensor com leitura recente fora da faixa coloca a zona fora da faixa;
  - a excursão só abre depois do tempo configurado no perfil da zona;
  - sensor calado vira `NO_SIGNAL`, nunca "normal";
  - o fim da excursão não libera lote.
- **Leituras do mundo real.** A telemetria trata leituras duplicadas, atrasadas e fora de ordem pelo horário do sensor. Também recusa e registra mensagem forjada, malformada ou com horário implausível.
- **Desligamento sem perda.** Sessão MQTT persistente e confirmação manual da mensagem só depois de gravá-la. Com SIGTERM, o broker guarda o que chegar e entrega na volta. Isso é testado a cada execução.
- **Estoque à prova de corrida:**
  - o razão de movimentações só aceita inserção;
  - o saldo é mantido por gatilho, com restrição que impede valor negativo;
  - quarentena e expedição travam as linhas sempre na mesma ordem, para não haver impasse.
- **Configuração por ambiente.** Toda configuração vem de variáveis de ambiente, com `/health/live` e `/health/ready` em cada serviço. É o mesmo formato que a implantação em nuvem vai usar.
- **Uma instalação por empresa.** Não é SaaS: cada empresa recebe o próprio ambiente, com banco, barramento e identidade separados. O modelo de dados já separa o estoque por **depositante** (dono da mercadoria), para servir a marketplaces, operadores logísticos e empresas de menor porte.

## Como rodar

**Requisitos:** Docker, Git e bash. Nada mais é instalado na máquina: build e testes rodam em contêineres.

- **Memória:** reserve 4 GB para o Docker. No Docker Desktop, isso fica em *Settings → Resources*.
- **Testado em:**
  - macOS em Apple Silicon (arm64), localmente;
  - Linux amd64, no CI, a cada push.
- **Windows:** não testado.

```bash
git clone https://github.com/maykonlincolnusa/m45.git
cd m45
scripts/check-env.sh   # confere Docker, memória da VM, disco e portas livres
scripts/up.sh          # gera o .env com segredos aleatórios, constrói uma imagem por vez e sobe
scripts/test.sh        # todos os testes, em contêineres, a partir de dados limpos (--keep-data mantém os dados)
```

### Encher o pátio

```bash
scripts/sim.sh rush-hour                 # chegam 6 caminhões
scripts/sim.sh truck-arrival             # chega mais um
scripts/sim.sh reader-offline doca-02    # o leitor da doca 2 para: a pessoa registra a etapa à mão, com o motivo
scripts/sim.sh normal                    # tudo volta ao normal
```

Em <http://localhost:3000/patio> dá para acompanhar os caminhões, aprovar ou recusar a doca sugerida e bloquear uma doca. O relógio do pátio é `YARD_CLOCK_SPEED`, no `.env`: 180 na demonstração. Fora do perfil `demo` ele é sempre 1, porque um relógio acelerado inventaria espera e dinheiro.

### Provocar uma excursão

O `.env` gerado usa o perfil `demo`: a câmara fria precisa ficar 30 s fora de 2–8 °C para abrir excursão. No perfil `padrao`, são 5 minutos.

```bash
scripts/sim.sh status                    # situação das zonas e dos sensores simulados
scripts/sim.sh cooling-failure CF-01     # a refrigeração da CF-01 falha e a câmara esquenta
docker compose logs -f telemetry         # depois de 30 s fora da faixa: "excursão aberta"
scripts/sim.sh normal                    # a câmara volta à faixa; após 30 s, "excursão encerrada (não libera lote)"
```

Outras falhas do simulador:

| Comando | O que acontece |
| --- | --- |
| `scripts/sim.sh door-open CF-01` | Pico curto de temperatura: não abre excursão |
| `scripts/sim.sh sensor-offline cf01-s2` | O sensor para de publicar e vira `NO_SIGNAL` |
| `scripts/sim.sh sensor-drift cf02-s1` | O sensor deriva e a divergência entre os dois sensores da zona é sinalizada |

### Relatório de falhas

- No painel, em <http://localhost:3000/relatorio>: por domínio, quantas falhas houve, quantas estão abertas, quanto duraram e o que não foi conferido.
- `scripts/report.sh` leva as mesmas ocorrências para o TensorBoard, em <http://127.0.0.1:6006>. Com `--export-only`, só gera os arquivos em `reports/`.

### Acesso e parada

- Painel em <http://localhost:3000>. O botão "Entrar" leva ao login do Keycloak.
- Modo TV em <http://localhost:3000/tv>: só leitura, sem login, sem nenhum botão. Atualiza a cada 5 s ([decisão 0020](docs/decisoes/0020-modo-tv.md)).
- Keycloak em <http://localhost:8180>.
  - Usuários de demonstração: `operador.demo`, `qualidade.demo` e `gestor.demo`.
  - As senhas são geradas no `.env`, nas variáveis `DEMO_*_PASSWORD`.
- `scripts/demo.sh` faz a cena completa pelo painel, num Chromium sem janela, e imprime cada passo com o horário. Com `--video`, grava a tela com legendas em `demo/cena-completa.webm`.
- `scripts/down.sh` para a TORRE e mantém os dados.
- `scripts/reset.sh` apaga contêineres, volumes e imagens locais da TORRE e sobe do zero. Ele pede confirmação e não mexe em nada fora do projeto.

## Testes

Tudo roda em contêiner, com o mesmo comando local e no CI. O `scripts/test.sh` começa de dados limpos: apaga só os volumes da TORRE e sobe de novo com o seed, para que toda execução parta do mesmo estado. As imagens ficam. Use `--keep-data` para rodar sobre os dados atuais.

| Grupo | O que cobre |
| --- | --- |
| Estáticos | Orçamento de memória e portas do compose, `buf lint`, contratos de eventos com exemplos, regras do seed |
| Infraestrutura | Isolamento entre bancos e permissões, TimescaleDB só na telemetria, MQTT sem acesso anônimo e com ACL por sensor, emissor OIDC e perfis do Keycloak |
| Unitários | Rodam dentro do build de cada imagem. Exemplos: regra de excursão em Go, física do simulador em Python. Se falharem, a imagem não é gerada |
| Aceite | Cenários de ponta a ponta contra a pilha no ar |
| Reinício | Para a telemetria e o pátio com SIGTERM enquanto os sensores e a portaria publicam, religa e confere que nenhuma leitura nem chegada se perdeu |
| Segurança | Portas, rede, token em toda rota, tokens forjados, gRPC só para o serviço de pedidos, entradas hostis, respostas sem detalhe interno, logs sem segredo ([0015](docs/decisoes/0015-testes-de-seguranca.md)) |
| Painel | Build de produção, CSP com nonce a cada requisição, cabeçalhos de segurança, nenhum sinal de modo de desenvolvimento |
| Navegador | A cena completa (aceite 1) pelas telas do painel, num Chromium de verdade, com login real no Keycloak. Também: serviço sem resposta nunca aparece como zero, falha durante a digitação não apaga o texto, e as telas cabem num celular |

### Critérios de aceite da Fase 1

| # | Critério | Situação |
| --- | --- | --- |
| 1 | Cena completa de ponta a ponta | Automatizado num navegador de verdade (`scripts/demo.sh`, também no `scripts/test.sh`), passando |
| 2 | Pico curto não abre excursão | Automatizado, passando |
| 3 | Sensor desligado vira `NO_SIGNAL`, nunca "normal" | Automatizado, passando |
| 4 | A mesma mensagem 3 vezes gera um único efeito | Automatizado na telemetria, no estoque e nos pedidos, passando |
| 5 | Quarentena e expedição simultâneas, 100 vezes: nunca expede bloqueado, nunca fica negativo | Automatizado, passando (os dois desfechos ocorrem; ver [0013](docs/decisoes/0013-pedidos-bloqueio-e-reatendimento.md)) |
| 6 | O fim da excursão não libera lote | Automatizado, passando |
| 7 | Perfil `operator` recebe 403 ao tentar liberar | Automatizado no estoque, nos pedidos e no BFF (com login real no Keycloak), passando |
| 8 | Liberação sem justificativa é recusada | Automatizado, passando |
| 9 | Estoque parado durante a excursão aplica a quarentena na volta, sem perda | Automatizado, passando |
| 10 | Registro de auditoria alterado é detectado no registro exato | Automatizado, passando (alteração, alteração com hash recalculado e exclusão) |
| 11 | Lote de outra zona continua disponível | Automatizado, passando |
| 12 | Subida do zero num clone novo | Etapa 7 (prévia já feita na Etapa 1) |

Além desses, a telemetria já tem testes de aceite para:
- abertura e encerramento da excursão por falha de refrigeração;
- divergência entre sensores, que é ativada e depois limpa;
- leitura isolada fora da faixa, que não abre excursão;
- leituras duplicadas, atrasadas e fora de ordem;
- mensagem com o identificador de outro sensor, recusada.

E o estoque, para:
- quarentena de todo o saldo da zona, de qualquer depositante, com evento dentro do contrato;
- lote guardado nas duas câmaras, que fica bloqueado só na parte que estava na zona da excursão;
- liberação pela qualidade, publicada uma única vez, e segunda decisão recusada;
- mensagem fora do contrato ou JSON quebrado, que vai para a fila de mensagens mortas sem travar o consumo.

E os pedidos, para:
- reserva FEFO dos pedidos do seed, sem lote vencido;
- caminho completo até a saída, com baixa no estoque por gRPC e eventos dentro do contrato;
- quarentena que bloqueia só os pedidos com saldo na zona afetada e devolve o pedido ao estado anterior depois da liberação;
- reatendimento de pedido bloqueado com lote de outra câmara;
- entrada inválida, ação inexistente e falta de saldo, com resposta clara.

E a auditoria, para:
- hash recalculado em Python, sem o código Go, igual ao do serviço em 300 registros;
- banco que recusa alterar a trilha, tanto pelo papel do serviço quanto pelo dono da tabela;
- perfis: linha do tempo para todos, busca e verificação só para qualidade e gestão;
- eventos de todos os serviços na trilha, com quem, o quê, quando, origem e conteúdo.

## Medições

Só entram aqui números medidos, com o comando e a máquina.

**Máquina:**
- MacBook com Apple A18 Pro (6 núcleos), 8 GiB de RAM e macOS 27.2.1;
- Docker Desktop 4.94.0, com a VM em aarch64 e 3916 MiB.

**Memória com a pilha inteira no ar, inclusive o BFF e o painel.** É o último passo do `scripts/test.sh`, que roda `docker stats --no-stream` depois dos testes (2026-12-31):

| Contêiner | Em uso | Limite |
| --- | --- | --- |
| keycloak | 554 MiB | 640 MiB |
| redpanda | 203 MiB | 448 MiB |
| postgres | 173 MiB | 320 MiB |
| orders | 153 MiB | 192 MiB |
| inventory | 114 MiB | 192 MiB |
| bff | 78 MiB | 160 MiB |
| web | 71 MiB | 160 MiB |
| simulator | 40 MiB | 64 MiB |
| audit | 21 MiB | 48 MiB |
| alerts | 16 MiB | 48 MiB |
| yard | 13 MiB | 48 MiB |
| telemetry | 11 MiB | 64 MiB |
| mosquitto | 4 MiB | 32 MiB |
| **Total** | **1451 MiB** | |

A soma dos limites de todos os contêineres declarados, com todos os profiles, é de 2736 MiB. O teto do projeto é 3072 MiB ([decisão 0002](docs/decisoes/0002-orcamento-de-memoria.md)). O `scripts/check-compose.sh` confere essa soma a cada execução de teste e no CI.

**Verificação da trilha de auditoria.** A cadeia inteira tinha 10.648 registros depois da suíte de testes. Foram 3 chamadas a `GET /verify`, do contêiner de testes e com a pilha no ar. O próprio serviço mediu 254, 171 e 872 ms.

**Ainda sem medição:** vazão e latência de ponta a ponta. O teste de carga MQTT está previsto para a Etapa 7. Até lá, este README não traz número de desempenho.

### Carga na telemetria (MQTT)

`scripts/load.sh` publica com as credenciais dos 6 sensores (QoS 1), em degraus de 20 s, e confere no banco o que foi gravado. Medido em 2026-12-23, num Apple A18 Pro com a VM do Docker de 6 CPUs e a pilha inteira no ar:

| Leituras/s | Confirmadas pelo broker | Gravadas | Perdidas | Latência p50 / p95 / p99 |
| --- | --- | --- | --- | --- |
| 60 | 1.200 | 1.200 | 0 | 2 / 9 / 26 ms |
| 300 | 6.000 | 6.000 | 0 | 1 / 6 / 11 ms |
| 600 | 12.000 | 12.000 | 0 | 1 / 4 / 19 ms |
| 1.200 | 24.000 | 24.000 | 0 | 0 / 8 / 33 ms |
| 2.400 | 48.000 | 34.286 | 13.714 | 71 / 2.829 / 3.217 ms |

- Picos na carga até 1.200/s: telemetria com 16 MiB e 23% de CPU, PostgreSQL com 101 MiB.
- A operação simulada gera 3 leituras/s; sem perda, a telemetria aguentou 400 vezes isso.
- A 2.400/s a telemetria gravou cerca de 1.660 leituras/s. O broker descartou o excedente, porque a fila por assinante é de 1.000 mensagens (`max_queued_messages`). Para operar acima disso, o caminho é gravar em lote ou ter mais de uma instância consumindo; os dois ficam registrados como limite conhecido.

## Modelo de alerta antecipado (Keras e TensorBoard)

Estudo separado do caminho de decisão ([decisão 0021](docs/decisoes/0021-modelo-de-alerta-antecipado.md)). Uma rede Keras pequena (11.044 parâmetros) lê os últimos 60 s dos dois sensores de uma câmara e diz a situação: normal, porta aberta, falha de refrigeração ou sensor descalibrado. Os dados são **sintéticos**, gerados pela física do próprio simulador com as constantes variando, e o modelo não foi validado com câmara real.

Resultado medido em `scripts/train.sh` (2026-12-23, Apple A18 Pro, contêiner arm64 com 6 CPUs; treino de 104,9 s, pico de 947 MiB):

- acurácia de 99,8% em 500 sequências de teste que o treino não viu;
- falha de refrigeração reconhecida em 125 de 125 casos, com mediana de 2 s depois do início;
- **antecedência sobre a regra da telemetria: mediana de 36 s**;
- nenhum alarme falso de falha em porta aberta, operação normal ou sensor descalibrado (0 de 125 em cada);
- na cena da demonstração, o alerta vem em 104 s, com a câmara ainda dentro da faixa; a regra abre a excursão em 140 s.

![Cena da demonstração: o modelo alerta antes da regra abrir a excursão](ml/results/cena-da-demonstracao.png)

Relatório completo em [ml/results/relatorio.md](ml/results/relatorio.md), com a matriz de confusão e as curvas de treino. `scripts/tensorboard.sh` abre os registros em <http://127.0.0.1:6006>. O modelo não abre excursão nem aplica quarentena: quem decide continua sendo a regra configurada e a qualidade.

## Segurança

O modelo de ameaças completo está em [docs/ameacas.md](docs/ameacas.md). O que já existe:

- **Segredos:**
  - ficam só no `.env` local, gerado por script com valores aleatórios;
  - o Git tem apenas o `.env.example`, com valores fictícios;
  - o CI roda o gitleaks em todo o histórico.
- **Contêineres:**
  - todos rodam sem root, sem capacidades do kernel e com `no-new-privileges`;
  - todos têm limite de memória;
  - todos usam sistema de arquivos somente leitura, menos o Redpanda (pendente para a Etapa 7).
- **Rede:**
  - os serviços e o simulador ficam numa rede interna, sem saída para a internet;
  - só `web` (3000), `bff` (4000) e Keycloak (8180) publicam porta, sempre em `127.0.0.1`;
  - o `web` só entrega as páginas e fica fora da rede interna: o navegador fala com o `bff`.
- **MQTT:**
  - sem acesso anônimo, com credencial por sensor e por leitor da portaria e das docas, e ACL que prende cada um ao próprio tópico;
  - a telemetria revalida cada mensagem: identificador igual ao do tópico, faixa física plausível e horário coerente.
- **Banco:** papel de serviço sem permissão de criar tabela. A trilha de auditoria tem só `INSERT` e `SELECT`, e um gatilho recusa alteração e exclusão até para o dono da tabela. A adulteração é detectável, não impossível: quem controla o banco inteiro pode reescrever a cadeia toda. Por isso, o hash mais recente vai para o log a cada minuto ([0017](docs/decisoes/0017-trilha-de-auditoria.md)).
- **APIs internas** ([decisão 0015](docs/decisoes/0015-testes-de-seguranca.md)):
  - toda rota de telemetria, estoque, pedidos, pátio e auditoria exige token OIDC válido, mesmo dentro da rede interna; só `/health` é anônimo e diz apenas UP ou DOWN;
  - só RS256, com emissor, audiência e validade conferidos; tokens forjados ou adulterados são recusados;
  - o gRPC do estoque aceita só a identidade do serviço de pedidos;
  - entrada estrita (campo desconhecido, caractere de controle e corpo acima de 64 KB são recusados) e nenhuma resposta revela pilha, SQL, caminho ou versão.
- **Testes de segurança** a cada execução do `scripts/test.sh`, contra a pilha no ar:
  - varredura TCP completa (1 a 65535) de cada contêiner, que só pode encontrar as portas esperadas;
  - rede interna sem rota para a internet;
  - tokens forjados, injeção SQL e entradas hostis;
  - portas publicadas na máquina, conferidas no Docker;
  - nenhum segredo do `.env`, token ou senha nos logs de nenhum contêiner.
- **Lacuna conhecida:** o Kafka e a API de administração do Redpanda ainda não têm autenticação dentro da rede interna. Fica para a Etapa 7 (SASL por serviço e ACL por tópico).
- **Cadeia de suprimentos:**
  - versões exatas, imagens fixadas por digest e GitHub Actions fixadas por SHA;
  - Trivy no repositório e em cada imagem construída;
  - CodeQL (análise estática) de C#, Go, Python e dos workflows;
  - os testes unitários rodam dentro do build.

## Dados públicos reais

Onde dá para usar dado real sem ferir as regras do projeto, a TORRE usa, sempre gravado no repositório, sem consulta à internet em execução ([0009](docs/decisoes/0009-dados-publicos-reais.md), [0022](docs/decisoes/0022-sem-api-de-temperatura.md)):

- **Destinos dos pedidos:** municípios reais do Rio de Janeiro, com o código oficial do IBGE.

Os sensores internos, o galpão, os produtos, os depositantes e os pedidos continuam fictícios.

## Estrutura do repositório

```text
.
├── compose.yaml          pilha completa, com limite de memória em cada contêiner
├── contracts/            JSON Schema dos eventos (CloudEvents) e protobuf do gRPC
├── infra/                PostgreSQL endurecido, tópicos, Mosquitto, Keycloak, migrações
├── seed/                 gerador e dados do galpão fictício
├── services/
│   ├── go/               telemetry, yard, alerts e audit
│   ├── dotnet/           inventory e orders
│   ├── bff/              API do painel (TypeScript, Fastify)
│   ├── web/              painel (Next.js)
│   └── simulator/        sensores e falhas
├── ml/                   modelo de alerta antecipado (Keras), relatório e registros do TensorBoard
├── tests/                executor pytest: estáticos, infraestrutura, aceite, segurança, navegador
├── scripts/              check-env, up, down, test, reset, sim, demo, load, train, report, tensorboard (bash 3.2)
└── docs/                 plano, progresso, ameaças e decisões
```

## Documentação

- [Plano da Fase 1](docs/plano-fase-1.md): premissas, ambiente, versões, arquitetura e riscos.
- [Progresso](docs/PROGRESSO.md): o que cada etapa entregou, com a saída real dos testes.
- [Modelo de ameaças](docs/ameacas.md).
- Decisões de arquitetura ([docs/decisoes](docs/decisoes)):
  - [0001](docs/decisoes/0001-versoes.md) versões fixadas e fontes;
  - [0002](docs/decisoes/0002-orcamento-de-memoria.md) orçamento de memória;
  - [0003](docs/decisoes/0003-postgres-servidor-unico.md) um servidor PostgreSQL, um banco por serviço;
  - [0004](docs/decisoes/0004-escopo-depositante-e-nucleo-neutro.md) uma instalação por empresa, depositante e núcleo neutro;
  - [0005](docs/decisoes/0005-organizacao-do-codigo.md) organização do código;
  - [0006](docs/decisoes/0006-testes-em-conteiner.md) testes em contêiner;
  - [0007](docs/decisoes/0007-posicoes-e-ordem-de-bloqueio.md) endereço da posição e ordem de bloqueio;
  - [0008](docs/decisoes/0008-seguranca-das-imagens.md) segurança das imagens;
  - [0009](docs/decisoes/0009-dados-publicos-reais.md) dados públicos reais (em parte substituída pela 0022);
  - [0010](docs/decisoes/0010-kafka-sem-compressao.md) mensagens Kafka sem compressão;
  - [0011](docs/decisoes/0011-regras-da-telemetria.md) regras da telemetria: excursão, sem sinal e divergência;
  - [0012](docs/decisoes/0012-decisao-da-qualidade-no-estoque.md) decisão da qualidade validada no próprio estoque;
  - [0013](docs/decisoes/0013-pedidos-bloqueio-e-reatendimento.md) bloqueio, desbloqueio e reatendimento de pedidos;
  - [0014](docs/decisoes/0014-nuvem-portavel-kubernetes-e-terraform.md) nuvem portável: Kubernetes e Terraform para Azure, AWS, Google Cloud e Oracle Cloud;
  - [0015](docs/decisoes/0015-testes-de-seguranca.md) testes de segurança contra vazamento de dados;
  - [0016](docs/decisoes/0016-processamento-de-dados-e-robustez.md) processamento de dados e robustez sob volume;
  - [0017](docs/decisoes/0017-trilha-de-auditoria.md) trilha de auditoria encadeada;
  - [0018](docs/decisoes/0018-api-do-painel.md) API do painel: sessão, perfis e eventos ao vivo;
  - [0019](docs/decisoes/0019-painel.md) painel em Next.js;
  - [0020](docs/decisoes/0020-modo-tv.md) modo TV: painel de parede, só leitura, sem login;
  - [0021](docs/decisoes/0021-modelo-de-alerta-antecipado.md) modelo de alerta antecipado de excursão (Keras e TensorBoard);
  - [0022](docs/decisoes/0022-sem-api-de-temperatura.md) sem API de temperatura: nada consulta a internet em execução.

## Roteiro

O núcleo é neutro de segmento: condição de armazenagem, perfil de telemetria da zona e motivo de bloqueio são configuração. Cada fase acrescenta capacidades ao mesmo núcleo, e elas ficam disponíveis para qualquer frente operacional, não só para a frente que dá nome à fase.

| Fase | Foco |
| --- | --- |
| 1 | Núcleo do galpão e cadeia fria farma (em andamento) |
| 2 | Produtos químicos: compatibilidade de armazenagem entre posições vizinhas, fichas de segurança e alertas |
| 3 | E-commerce, frota e planejamento: canais de venda simulados, integração com ERP, previsão de demanda |
| 4 | Energia, indústria e segurança de automação, sempre em modo somente leitura sobre os equipamentos |

O segmento alimentício usa o núcleo e a cadeia fria da Fase 1, com perfis de zona próprios.

## Licença

Todos os direitos reservados ([LICENSE](LICENSE)). O código está publicado para consulta e avaliação; qualquer uso depende de autorização por escrito do titular.

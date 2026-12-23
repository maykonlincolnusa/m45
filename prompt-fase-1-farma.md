# Prompt da Fase 1: núcleo do galpão + farma

> Como usar: crie uma pasta vazia, abra o Claude Code nela, salve este arquivo lá dentro e escreva:
> "Leia prompt-fase-1-farma.md inteiro e comece pela Etapa 0."

> **Nota (2026-12-23):** este é o prompt original, mantido sem alterações. Os ajustes de escopo decididos depois
> (depositante no modelo, núcleo neutro, roteiro com fase de alimentos, uma instalação por empresa)
> estão em [docs/decisoes/0004-escopo-depositante-e-nucleo-neutro.md](docs/decisoes/0004-escopo-depositante-e-nucleo-neutro.md).

---

## 1. Contexto

Você vai construir a Fase 1 da **TORRE** (nome provisório), uma torre de controle para galpões logísticos. Ela se conecta à operação e mostra risco, bloqueio e não conformidade em tempo real.

O projeto completo terá 16 microsserviços em 4 fases: farma, química, e-commerce, energia/indústria. **Construa só a Fase 1.** Não crie pastas, stubs ou código das fases futuras.

O sistema é uma demonstração técnica com dados simulados. Nenhum texto do repositório pode sugerir cliente real, uso em produção ou certificação regulatória.

### A cena que precisa funcionar

1. A câmara fria CF-01 começa a esquentar.
2. A telemetria percebe que a temperatura passou do limite por tempo suficiente e abre uma excursão.
3. O estoque coloca em quarentena os lotes que estão naquela câmara.
4. Os pedidos que usam esses lotes travam e não saem pela doca.
5. O gestor vê tudo no painel sem recarregar a página.
6. A qualidade analisa e libera ou reprova cada lote, com justificativa.
7. Cada passo fica na trilha de auditoria, e dá para provar que ninguém alterou o histórico.

Se essa cena não roda de ponta a ponta, a fase não está pronta.

---

## 2. Regras de trabalho

- Trabalhe por etapas (seção 9). Ao fim de cada uma: rode os testes, mostre a saída real, atualize `docs/PROGRESSO.md`, faça commit local e **pare para eu testar**.
- Nunca diga que algo funciona sem ter executado. Se falhou, mostre o erro.
- Não use mock no lugar de comportamento prometido. Só o galpão e os sensores são simulados, e isso fica visível na tela.
- Não coloque números de desempenho no README sem ter medido. Informe o comando e a máquina usada.
- Não faça push, não crie recurso em nuvem e não rode nada que gere custo sem a minha confirmação.
- Em decisão pequena, escolha e registre em `docs/decisoes/`. Pergunte só quando a escolha mudar escopo, custo ou segurança.
- Antes de fixar versões, consulte a versão estável atual de cada dependência. Fixe versões exatas, sem `latest`.
- Código, nomes técnicos e commits em inglês. Telas, mensagens ao usuário e documentação em português do Brasil.
- Crie um `CLAUDE.md` curto com estas regras, os comandos do projeto e o mapa dos serviços.

---

## 3. Ambiente

- macOS em Apple Silicon (arm64), MacBook Neo com **8 GB de RAM**. A memória é a maior restrição desta fase: trate-a como requisito.
- Só Docker (Docker Desktop ou equivalente) e Git podem ser obrigatórios. Builds e testes rodam em contêiner.
- A soma dos limites de memória do `docker compose` deve ficar em **até 3 GB**, com limite por contêiner. Na Etapa 0, oriente a configurar a máquina virtual do Docker com 4 GB e meça o consumo real com `docker stats` ao fim de cada etapa.
- Construa uma imagem por vez (`COMPOSE_PARALLEL_LIMIT=1`). O painel roda em build de produção no compose, não em modo de desenvolvimento.
- Crie profiles no compose para subir só o necessário em cada etapa. Observabilidade fica em profile próprio, desligado por padrão.
- Todas as imagens precisam ter versão `linux/arm64` nativa. Não use emulação.
- As imagens para a Azure são `linux/amd64` e saem do CI no GitHub Actions, não deste computador.
- Testes pesados (carga, 100 repetições de concorrência, varreduras) rodam também no CI. Se algo não couber nos 8 GB, avise e proponha o CI ou o GitHub Codespaces. Não reduza o teste em silêncio.
- Scripts em bash na pasta `scripts/`, compatíveis com o bash 3.2 do macOS: `up.sh`, `down.sh`, `test.sh`, `demo.sh`, `reset.sh`.

---

## 4. Serviços

| Serviço | Linguagem | Responsabilidade |
|---|---|---|
| `inventory` | C# / .NET 10 (LTS) | Produtos, lotes, posições, movimentações, quarentena |
| `orders` | C# / .NET 10 (LTS) | Pedidos, reserva, separação, expedição, docas |
| `telemetry` | Go | Leituras de sensores, excursões, sensor sem sinal |
| `audit` | Go | Trilha de auditoria encadeada por hash |
| `bff` | TypeScript / Node LTS (Fastify) | API única para o painel, autenticação, tempo real |
| `web` | Next.js / TypeScript | Painel |
| `simulator` | Python | Sensores e falhas do galpão fictício |

### Infraestrutura local

- **Redpanda** em um nó, em modo de desenvolvimento com memória limitada, usando só recursos do protocolo Kafka padrão
- **PostgreSQL** em um servidor, com um banco e um usuário por serviço. Nenhum serviço acessa o banco do outro.
- **TimescaleDB, edição Apache 2 (imagem `-oss`)**, só no banco de telemetria
- **Mosquitto** (MQTT) com usuário e senha. Acesso anônimo desligado.
- **Keycloak** com realm importado por arquivo e memória da JVM limitada. Se não couber no orçamento de memória, proponha um provedor OIDC mais leve antes de trocar.

### Restrições para a Azure funcionar depois

- O PostgreSQL gerenciado da Azure oferece a edição Apache 2 do TimescaleDB. Use hypertable e `time_bucket`. **Não use** continuous aggregates, compressão nem políticas de retenção. Se precisar de resumo por minuto, o serviço de telemetria grava em tabela própria.
- O barramento na Azure será o Event Hubs pelo protocolo Kafka. Use no máximo **5 tópicos** nesta fase e não dependa de log compaction nem de transações Kafka.
- Toda configuração vem de variável de ambiente, incluindo SASL/TLS do Kafka e TLS do Postgres.
- Autenticação por OIDC padrão, sem código preso ao Keycloak.
- Todo serviço tem `/health/live` e `/health/ready` e encerra sem perder mensagem ao receber SIGTERM.

---

## 5. Regras de negócio

### Estoque

- O lote tem produto, número, fabricação, validade, quantidade e situação: `AVAILABLE`, `QUARANTINE`, `REJECTED`, `EXPIRED`.
- Um lote pode estar em várias posições. Cada posição pertence a uma zona, como CF-01, CF-02 ou SECA.
- Produto refrigerado não pode ser endereçado em zona seca.
- Saída por **FEFO**: vence primeiro, sai primeiro.
- O saldo vem de um livro de movimentações que só recebe inserção. Correção é uma nova movimentação.
- A quarentena é por saldo na zona afetada: o mesmo lote guardado em outra câmara continua disponível.
- Saldo nunca fica negativo, garantido no banco.

### Telemetria

- Cada zona tem faixa mínima, máxima e tempo máximo fora da faixa, configuráveis. São **parâmetros de demonstração**, não limites regulatórios. Deixe isso escrito na tela e no README.
- Perfil padrão das câmaras frias: 2 °C a 8 °C, 5 minutos. Perfil `demo`: mesma faixa, 30 segundos.
- Abre excursão quando a leitura fica fora da faixa pelo tempo configurado. Uma leitura isolada fora da faixa não abre.
- Uma excursão por zona de cada vez. Ela encerra só depois de a temperatura ficar dentro da faixa pelo mesmo tempo.
- Sensor sem enviar dado gera o estado `NO_SIGNAL`. **Falta de leitura nunca aparece como temperatura normal.**
- Cada zona tem dois sensores. Se divergirem mais que o limite configurado, gere alerta de divergência.
- Sensor com calibração vencida aparece marcado no painel.
- Trate leitura duplicada, atrasada e fora de ordem usando o horário do sensor, e guarde também o horário de chegada.

### Quarentena e qualidade

- Excursão aberta coloca em quarentena o saldo da zona, automaticamente.
- **O fim da excursão não libera nada.** Só um usuário com perfil `quality` libera ou reprova, com justificativa obrigatória.
- O sistema não conclui se o medicamento está bom para uso. Ele bloqueia, mostra os dados e registra a decisão humana.

### Expedição

- Pedido: `CREATED → RESERVED → PICKING → READY → SHIPPED`, mais `BLOCKED` e `CANCELLED`.
- Quarentena bloqueia todo pedido não expedido que usa o saldo afetado.
- Pedido bloqueado pode ser reatendido com outro lote disponível, por ação do operador.
- A confirmação de saída faz uma chamada gRPC ao estoque, que confere e baixa o saldo **na mesma transação, com bloqueio de linha**. Se a quarentena e a saída acontecerem juntas, só uma vence.
- Se um lote saiu entre a primeira leitura fora da faixa e o bloqueio, registre `SHIPPED_DURING_EXCURSION` e mostre em destaque para a qualidade.

### Auditoria

- Consome os eventos de todos os serviços e grava quem, o quê, quando, origem e conteúdo.
- Cada registro guarda o SHA-256 do registro anterior somado ao próprio conteúdo em JSON canônico.
- O usuário do banco usado pelo serviço só tem `INSERT` e `SELECT`.
- `GET /verify` percorre a cadeia e aponta o primeiro registro quebrado.
- Na documentação, descreva como "adulteração detectável", não como "impossível de alterar". Explique o limite: quem controla o banco inteiro poderia reescrever a cadeia toda.

---

## 6. Eventos e contratos

Tópicos: `telemetry.events.v1`, `inventory.events.v1`, `orders.events.v1`, `audit.actions.v1`, `dlq.v1`.

- Envelope CloudEvents em JSON, com `id`, `type`, `source`, `time`, `subject`, `correlationid`.
- JSON Schemas em `contracts/events/` e protobuf em `contracts/proto/`. O CI valida produtores e consumidores contra eles.
- **Outbox transacional** em `inventory`, `orders` e `telemetry`: o evento é gravado na mesma transação do dado.
- Consumidores idempotentes, com tabela de eventos processados. A mesma mensagem entregue duas vezes não muda o resultado.
- Chave de partição que preserve a ordem por zona ou por pedido.
- Após tentativas com espera crescente, a mensagem vai para `dlq.v1` com o motivo.
- O `correlationid` nasce na excursão e segue até a auditoria. O painel usa esse código para montar a linha do tempo.

---

## 7. Painel

Perfis: `operator`, `quality`, `manager`. A permissão é verificada no servidor, não só escondida na tela.

Telas:

1. **Torre:** zonas com temperatura atual, situação, excursões abertas, pedidos bloqueados, sensores sem sinal
2. **Zona:** gráfico de temperatura com a faixa permitida e o período de excursão destacado
3. **Lotes:** busca, saldo por posição, validade, situação
4. **Quarentena:** fila da qualidade, com dados da excursão e botões de liberar e reprovar
5. **Pedidos:** situação, motivo do bloqueio, reatender
6. **Linha do tempo:** tudo que aconteceu em uma excursão, do sensor à decisão
7. **Auditoria:** busca e verificação da cadeia

Requisitos:

- Tempo real por SSE, com reconexão automática e aviso visível quando os dados estiverem desatualizados
- Faixa fixa no topo: "Ambiente de demonstração com dados simulados"
- Situação indicada por texto e ícone, não só por cor. Funciona no celular.
- Visual sóbrio de sala de operação: denso, legível, sem gradiente nem enfeite

---

## 8. Dados simulados e segurança

**Seed:** 1 galpão fictício no Rio de Janeiro, 3 zonas (CF-01, CF-02, SECA), 6 sensores, 3 docas, 12 produtos com nomes inventados, cerca de 40 lotes com validades variadas e 15 pedidos. Não use marca, empresa ou pessoa real.

**Simulador**, com comandos por script e por botão restrito ao perfil `manager`:
`normal`, `cooling-failure CF-01`, `sensor-offline`, `sensor-drift`, `door-open` (pico curto que **não** pode abrir excursão).

**Segurança:**

- Nenhum segredo no Git. Use `.env.example` com valores fictícios e gere o `.env` local por script.
- Contêineres sem root, com sistema de arquivos somente leitura quando possível
- Validação de entrada em toda borda, limite de requisições no BFF, CORS restrito
- Só `web`, `bff` e Keycloak expõem porta na máquina, presos a `127.0.0.1`
- CI no GitHub Actions: build, testes, gitleaks e trivy
- `docs/ameacas.md` com modelo de ameaças curto: sensor falso, mensagem repetida, usuário interno, segredo vazado

---

## 9. Etapas

**Etapa 0. Verificação e plano.** Confira Docker, RAM, disco e portas livres. Mostre versões escolhidas, árvore de pastas e dúvidas que realmente bloqueiem. Pare.

**Etapa 1. Base.** Compose com a infraestrutura, contratos, seed, scripts e CI. Pronto quando `up.sh` deixa tudo saudável.

**Etapa 2. Telemetria.** Simulador, MQTT, hypertable, excursão, sensor sem sinal. Pronto quando `cooling-failure` abre uma excursão e `door-open` não abre.

**Etapa 3. Estoque.** Lotes, movimentações, FEFO, quarentena por evento, liberação pela qualidade.

**Etapa 4. Pedidos.** Reserva, bloqueio, reatendimento e confirmação de saída por gRPC.

**Etapa 5. Auditoria e BFF.** Cadeia de hash, verificação, autenticação, perfis e SSE.

**Etapa 6. Painel e cena completa.** As 7 telas e o `demo.sh`, que executa a cena da seção 1 e imprime cada passo com horário.

**Etapa 7. Endurecimento e README.** Testes de falha, teste de carga da telemetria com k6 ou ferramenta equivalente para MQTT, diagrama em Mermaid, README com capturas reais e instruções.

**Etapa 8. Azure. Só comece quando eu escrever "pode preparar a Azure".** Detalhes na seção 11.

---

## 10. Testes de aceite

Todos automatizados:

1. A cena completa passa em teste de ponta a ponta.
2. Pico curto de temperatura não abre excursão.
3. Sensor desligado vira `NO_SIGNAL` e nunca "normal".
4. A mesma mensagem entregue 3 vezes produz um único efeito.
5. Quarentena e saída disparadas ao mesmo tempo, 100 repetições: nunca sai saldo já bloqueado e o saldo nunca fica negativo.
6. Fim da excursão não libera lote.
7. `operator` recebe 403 ao tentar liberar quarentena direto pela API.
8. Liberação sem justificativa é recusada.
9. Parar o `inventory` durante uma excursão e religar: a quarentena é aplicada sem perda.
10. Alterar um registro de auditoria direto no banco, com usuário administrador: `/verify` aponta o registro exato.
11. O lote em outra zona continua disponível.
12. Reset completo e subida do zero funcionam em uma pasta recém-clonada.

---

## 11. Etapa 8: Azure

Primeiro me entregue o plano e a estimativa mensal, com preços consultados na hora. Espere o meu "ok" antes de criar qualquer recurso.

- Terraform em `infra/azure/`, com estado remoto e variáveis sem segredo
- **Azure Container Apps** para todos os serviços, inclusive Go, Node e Python
- **Azure Database for PostgreSQL Flexible Server**, com `timescaledb` liberado na lista de extensões
- **Event Hubs, camada Standard** (a Basic não aceita o protocolo Kafka)
- **Container Registry**, **Key Vault** e **identidade gerenciada**, sem senha em variável comum
- Mosquitto e simulador só na rede interna do ambiente, sem MQTT exposto à internet
- Compare Keycloak em contêiner com Microsoft Entra ID e recomende um, com custo
- Deploy por GitHub Actions com OIDC, sem credencial fixa
- Alerta de orçamento criado **antes** dos demais recursos
- Scripts `azure-start.sh` e `azure-stop.sh` para ligar só nas demonstrações, e `azure-destroy.sh` que pede confirmação
- Diga claramente quais recursos continuam cobrando com tudo parado

---

## 12. Entrega final

- Os 12 testes passando, com a saída mostrada
- `demo.sh` rodando do zero
- README em português com resumo em inglês: problema, arquitetura, como rodar, decisões, limites conhecidos
- Lista honesta do que ficou incompleto

Comece pela Etapa 0.

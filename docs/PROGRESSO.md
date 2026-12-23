# Progresso da Fase 1

| Etapa | Situação | Data |
| --- | --- | --- |
| 0. Verificação e plano | Concluída | 2026-12-23 |
| 1. Base | Concluída; aguardando teste do usuário | 2026-12-23 |
| 2. Telemetria | Não iniciada | |
| 3. Estoque | Não iniciada | |
| 4. Pedidos | Não iniciada | |
| 5. Auditoria e BFF | Não iniciada | |
| 6. Painel e cena completa | Não iniciada | |
| 7. Endurecimento e README | Não iniciada | |
| 8. Azure | Só após "pode preparar a Azure" | |

## Etapa 1: base

### Feito

- **`compose.yaml`** com PostgreSQL, Redpanda, criação dos tópicos, Mosquitto, Keycloak e o executor de testes (profile `test`). Em todos os contêineres:
  - limite de memória;
  - nenhum roda como root, com `cap_drop: ALL` e `no-new-privileges`;
  - sistema de arquivos somente leitura;
  - rede interna sem saída para a internet. Só o Keycloak publica porta, em `127.0.0.1:8180`.
- **PostgreSQL** ([0003](decisoes/0003-postgres-servidor-unico.md), [0008](decisoes/0008-seguranca-das-imagens.md)):
  - imagem derivada da `2.24.0-pg18-oss`;
  - um banco e dois papéis (`_owner` e `_app`) por serviço;
  - TimescaleDB só no `telemetry`;
  - auditoria só com `INSERT` e `SELECT`;
  - 0 vulnerabilidades HIGH/CRITICAL depois do endurecimento.
- **Redpanda:** os 5 tópicos, com 3 partições, `cleanup.policy=delete` e retenção de 7 dias. A criação automática de tópicos está desligada.
- **Mosquitto:** sem acesso anônimo, uma credencial por sensor e ACL que prende cada sensor ao próprio tópico.
- **Keycloak 26.8.4:**
  - build otimizado e realm importado por arquivo, com segredos vindos do `.env`;
  - perfis `operator`, `quality` e `manager` no claim `roles`, com `aud=torre-bff`;
  - emissor público `http://localhost:8180`.
- **Contratos:** envelope CloudEvents, 13 tipos de evento em 5 schemas, catálogo com a chave de partição, exemplos e gRPC `StockService` (o `buf lint` passa).
- **Seed fictício** (`seed/generate.py` → `seed/warehouse.json`):
  - 3 depositantes de portes diferentes, 3 zonas, 6 sensores (1 com calibração vencida), 3 docas;
  - 32 posições com rua, módulo e nível ([0007](decisoes/0007-posicoes-e-ordem-de-bloqueio.md));
  - 12 produtos, 40 lotes (2 vencidos; 3 guardados nas duas câmaras) e 15 pedidos.
- **Scripts:** `gen-env`, `check-compose`, `up`, `down`, `reset` e `test`, todos em bash 3.2. O `up.sh` constrói uma imagem por vez, recusa subir se faltar memória na VM, espera a pilha ficar saudável, trata reinício durante a subida como falha e confere a arquitetura das imagens.
- **CI** (`.github/workflows/ci.yml`): gitleaks, Trivy (repositório e imagens), testes estáticos, subida completa e testes de infraestrutura. Actions fixadas por SHA e imagens por digest.
- **Documentação:** rascunho de [ameacas.md](ameacas.md) e decisões [0007](decisoes/0007-posicoes-e-ordem-de-bloqueio.md) e [0008](decisoes/0008-seguranca-das-imagens.md). Prompt de química guardado em [referencias/](referencias/prompt-quimica.md), sem código.

### Problemas encontrados e corrigidos

1. O `docker compose up --wait` trata o `kafka-init` (que roda uma vez e termina com 0) como falha. Troquei por uma espera própria (`wait_for_stack`).
2. O `mosquitto_passwd` precisa de `/tmp` gravável. Ganhou um tmpfs.
3. **PostgreSQL sem bancos:** o script montado do Mac não executava dentro do contêiner ("bad interpreter: Permission denied"), e o Keycloak entrou em ciclo de reinício. Somavam-se dois defeitos do script original da imagem, que instalava o TimescaleDB no `template1` e chamava `alter_job`, inexistente na edição Apache. Resolvido com a imagem derivada. A espera passou a reprovar serviço que reinicia durante a subida.
4. A checagem de arquitetura não funcionava com o armazenamento de imagens do containerd. Passou a consultar pela referência da imagem.
5. Um teste meu esperava 401 para senha errada no Keycloak, mas a resposta correta pela RFC 6749 é 400 `invalid_grant`. Corrigi o teste.

### Teste: saída real de `scripts/reset.sh --yes` seguido de `scripts/test.sh` (2026-12-23 10:53)

```text
[10:53:45] construindo imagens, uma de cada vez
[10:53:45]   build: keycloak
[10:53:45]   build: postgres
[10:53:46] subindo (limites somam até 1504 MiB)
[10:53:52] aguardando todos os serviços ficarem saudáveis (até 300 s)
[10:54:40] conferindo a arquitetura das imagens em execução (arm64)
SERVICE     STATUS
keycloak    Up 48 seconds (healthy)
mosquitto   Up 54 seconds (healthy)
postgres    Up 53 seconds (healthy)
redpanda    Up 54 seconds (healthy)
[10:54:41] TORRE no ar
[10:54:41] == compose: orçamento de memória e portas
[10:54:41]    ok: check-compose
[10:54:41] == protobuf: buf lint
[10:54:41]    ok: buf lint
[10:54:42]    ok: build tests
[10:54:42] == contratos e seed (pytest -m static)
====================== 33 passed, 17 deselected in 0.23s =======================
[10:54:43]    ok: pytest static
   tópicos: audit.actions.v1 dlq.v1 inventory.events.v1 orders.events.v1 telemetry.events.v1
[10:54:43]    ok: exatamente os 5 tópicos da Fase 1
   auto_create_topics_enabled: false
[10:54:43]    ok: criação automática de tópicos desligada
[10:54:44]    ok: audit.actions.v1: delete (sem compaction) e retenção de 7 dias
[10:54:44]    ok: dlq.v1: delete (sem compaction) e retenção de 7 dias
[10:54:44]    ok: inventory.events.v1: delete (sem compaction) e retenção de 7 dias
[10:54:44]    ok: orders.events.v1: delete (sem compaction) e retenção de 7 dias
[10:54:44]    ok: telemetry.events.v1: delete (sem compaction) e retenção de 7 dias
[10:54:44] == infraestrutura (pytest -m infra)
====================== 17 passed, 33 deselected in 7.99s =======================
[10:54:53]    ok: pytest infra
[10:54:53] == arquitetura das imagens em execução (arm64)
[10:54:54]    ok: sem emulação
[10:54:54] == consumo de memória (docker stats)
NAME                MEM USAGE / LIMIT   MEM %
torre-keycloak-1    496.9MiB / 640MiB   77.64%
torre-mosquitto-1   3.238MiB / 32MiB    10.12%
torre-postgres-1    103.3MiB / 320MiB   32.27%
torre-redpanda-1    110.8MiB / 448MiB   24.72%
[10:54:56] TODOS OS TESTES PASSARAM
```

Os 17 testes de infraestrutura cobrem:
- isolamento entre bancos (4 serviços);
- TimescaleDB 2.24.0 com licença Apache, só no `telemetry`;
- papel do serviço sem poder criar tabela;
- auditoria só com `INSERT` e `SELECT`;
- MQTT anônimo e com senha errada recusados;
- sensor forjando outro sensor ignorado, e o serviço de telemetria sem poder publicar leituras;
- emissor OIDC público;
- cada usuário de demonstração recebe exatamente o seu perfil;
- senha errada sem token, e o cliente do BFF sem *password grant*.

**Subida do zero em clone novo** (prévia do aceite 12, 2026-12-23 10:56): `git clone` numa pasta temporária, sem `.env` e sem imagens locais, seguido de `scripts/reset.sh --yes` e `scripts/test.sh`. Resultado: `.env criado com 24 segredos aleatórios`, tudo saudável em 55 s e `TODOS OS TESTES PASSARAM` (33 estáticos e 17 de infraestrutura). Ressalva: o cache de build do Docker estava aquecido, então não foi um build "a frio".

Teste negativo do `check-compose.sh`, numa cópia com porta em `0.0.0.0` e limite estourado: reprovou as duas coisas (`exit=1`).

Trivy no repositório: 0 achados HIGH/CRITICAL. Nas imagens: PostgreSQL com 0; Keycloak com 7 HIGH, todos ainda sem correção publicada (ver [0008](decisoes/0008-seguranca-das-imagens.md)).

### Memória

Medida com `docker stats` (tabela acima): **714 MiB em uso**. A soma dos limites, com todos os profiles, é de 1632 MiB. O Keycloak usa 497 de 640 MiB (78%) e é o ponto a vigiar. Da subida do zero (`reset.sh`) até tudo saudável: cerca de 60 s.

### Como testar

1. `scripts/reset.sh` (pede confirmação; apaga só os dados da TORRE), depois `scripts/test.sh`. O resultado esperado é `TODOS OS TESTES PASSARAM`.
2. Abra <http://localhost:8180/realms/torre/account> e entre com `operador.demo`. A senha está no `.env`, em `DEMO_OPERATOR_PASSWORD`.
3. `scripts/down.sh` para parar mantendo os dados.

### Pendências

- O CI ainda não rodou no GitHub: não há push nem remoto configurado.
- Decidir a fonte de dado público real antes da Etapa 2 (plano, seção 10).
- Ordem das fases futuras: químico antes ou depois de alimentício.

## Etapa 0: verificação e plano

### Feito

- Ambiente verificado: Docker, RAM, disco, portas, arquitetura da VM e swap.
- Versões estáveis atuais consultadas nas fontes oficiais e fixadas ([0001](decisoes/0001-versoes.md)).
- Orçamento de memória por contêiner ([0002](decisoes/0002-orcamento-de-memoria.md)).
- Plano, arquitetura e árvore de pastas ([plano-fase-1.md](plano-fase-1.md)).
- Escopo ajustado com o usuário: uma instalação por empresa (não SaaS), depositante no modelo, núcleo neutro e alimentício como Fase 2 ([0004](decisoes/0004-escopo-depositante-e-nucleo-neutro.md)).
- `CLAUDE.md` e o script `scripts/check-env.sh`.

### Teste: saída real de `scripts/check-env.sh` (2026-12-23 10:23)

```text
== Host ==
  [ok]    arquitetura arm64
  [ok]    RAM física: 8 GiB
  [ok]    disco livre: 37 GiB
  [ok]    git version 2.54.0 (Apple Git-157)
  [ok]    bash 3.2.57(1)-release
== Docker ==
  [ok]    Docker Engine 29.8.2
  [ok]    Docker Compose version v5.5.1
  [ok]    VM do Docker em aarch64 (nativo)
  [ok]    memória da VM: 3916 MiB
  [ok]    CPUs da VM: 6
== Outros contêineres em execução (fora do projeto torre) ==
  [ok]    nenhum
== Portas no host (127.0.0.1) ==
  [ok]    porta 3000 livre
  [ok]    porta 4000 livre
  [ok]    porta 8180 livre

Resultado: 0 falha(s), 0 aviso(s).
exit=0
```

Swap da VM, lido em `/proc/meminfo` de um contêiner descartável: `SwapTotal: 1048572 kB`.

### Memória (`docker stats`)

Ainda não há contêineres da TORRE; a primeira medição será no fim da Etapa 1.

### Como testar

1. Rode `scripts/check-env.sh` e confira se termina com `0 falha(s)`.
2. Confira no Docker Desktop as configurações da seção 2 do plano (memória 4 GB, Rosetta desligado).
3. Revise as versões, o escopo e a árvore de pastas no plano.

### Pendências para a Etapa 1

- Medir o Keycloak com heap limitado; se passar de 640 MiB, propor alternativa antes de trocar.
- Fixar os digests das imagens base ao escrever os Dockerfiles.

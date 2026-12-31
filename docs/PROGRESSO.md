# Progresso da Fase 1

| Etapa | Situação | Data |
| --- | --- | --- |
| 0. Verificação e plano | Concluída | 2026-12-23 |
| 1. Base | Concluída | 2026-12-23 |
| 2. Telemetria | Concluída | 2026-12-23 |
| 3. Estoque | Concluída | 2026-12-23 |
| 4. Pedidos | Concluída | 2026-12-23 |
| 5. Auditoria e BFF | Concluída | 2026-12-23 |
| 6. Painel e cena completa | Concluída | 2026-12-23 |
| 7. Endurecimento e README | Em andamento (teste de carga feito) | 2026-12-23 |
| 8. Nuvem portável (Kubernetes + Terraform: Azure, AWS, Google Cloud, Oracle Cloud) | Planejada ([0014](decisoes/0014-nuvem-portavel-kubernetes-e-terraform.md)); nenhum recurso em nuvem criado | |
| 9. Logística: pátio, docas e tempo de espera dos caminhões | Em andamento (partes 1, 2 e 3 concluídas) | 2026-12-31 |

Camada de segurança contra vazamento de dados ([0015](decisoes/0015-testes-de-seguranca.md)): ativa desde 2026-12-23, entre as Etapas 4 e 5, e cresce a cada etapa.

## Etapa 9, parte 3: central de alertas e uma tela por domínio (2026-12-31)

### Feito

- Serviço novo `alerts` (Go), com banco e tópico próprios (`alerts.events.v1`, o sétimo): uma fila com os problemas de todos os domínios, na ordem da perda, com quem está cuidando e envio à gestão quando ninguém assume ([0024](decisoes/0024-central-de-alertas.md)).
- Vigia dos serviços e conferência automática da trilha de auditoria, a cada minuto.
- Etapa mais lenta que o normal, aprendida do histórico da própria instalação.
- Menu com uma tela para cada domínio do incidente. São novas: Temperatura, Excursões, Qualidade e Relatório. A Torre passa a mostrar o que resolver primeiro.
- Temperatura por frente da operação (armazenagem, separação e expedição, docas, caminhões no pátio) e, em cada câmara, produtos, donos da mercadoria e pedidos em risco.
- Relatório de falhas por domínio no painel e, com `scripts/report.sh`, no TensorBoard.

### Problemas encontrados e corrigidos

- A central anunciava problemas antigos ao ler os eventos guardados. Agora ela conhece o passado, mas só anuncia o que acompanha ao vivo.
- Um aviso ficava preso na tela se o evento de fim se perdesse. O retrato periódico da zona o encerra.
- Cada carga que saiu durante uma excursão virava um aviso. Cerca de cem deles tiraram a câmara quente do topo da fila, e a cena completa reprovou. Agora é um aviso por zona, com a contagem.
- O menu lateral estava desalinhado. Ícones, textos, contadores e logo passaram a dividir as mesmas colunas, e um teste no navegador confere.

### Testes

Sobre os dados de uma instalação em uso, em grupos executados ao mesmo tempo, e não numa rodada única de `scripts/test.sh`:

```text
pytest static                                       48 passed
pytest infra                                        23 passed
pytest web                                          12 passed
aceite: telemetria, estoque, pedidos, pátio + TV    41 passed in 590.96s
aceite: auditoria, BFF + segurança do BFF           29 passed in 15.04s
aceite: central de alertas                           6 passed (4 em 99.21s, 2 em 132.36s)
aceite: lista de pedidos em aberto                   1 passed
segurança: portas, tokens, entradas hostis          51 passed in 233.86s
serviços parados com SIGTERM                         3 passed, e 2 passed com o estoque parado
navegador: cena completa e modo TV                   2 passed in 123.20s
navegador: comportamento do painel                   6 passed in 64.72s
logs: 10428 linhas varridas, nenhum segredo
```

Duas execuções falharam antes, por causa dos testes: um esperava o valor errado de um campo, e dois grupos esvaziaram o mesmo pátio ao mesmo tempo. As duas passaram depois da correção.

### Memória

No fim, 1451 MiB em uso (`docker stats`), com a central em 16 de 48 MiB. A soma dos limites do compose é de 2736 MiB ([0002](decisoes/0002-orcamento-de-memoria.md)).

### Pendências

- Uma rodada única de `scripts/test.sh`, a partir de dados limpos, com a central incluída. O CI faz isso a cada push.
- Depois da última correção (cargas agrupadas por zona), foram repetidos os testes unitários, a cena completa e um dos seis testes de aceite da central.

## Etapa 9, parte 2: pátio e docas (2026-12-31)

### Feito

- Serviço novo `yard` (Go), com banco, credenciais e tópico próprios (`yard.events.v1`, o sexto): permanência de cada caminhão, relógio de espera, alerta antes do limite, sugestão de doca com aprovação de uma pessoa e comprovante com os registros da trilha ([0023](decisoes/0023-patio-e-docas.md)).
- Tela "Pátio e docas", comprovante por caminhão e contadores do pátio no modo TV.
- Leitores simulados da portaria e das docas, cada um com a própria credencial MQTT.
- `db-init`: cria a cada subida os bancos e papéis que faltarem, sem tocar nos que existem. Uma instalação antiga ganha o pátio sem perder dados.

### Problemas encontrados e corrigidos

- Um caractere nulo numa mensagem MQTT parava a leitura de todos os sensores. A mensagem agora é recusada, e as outras seguem.
- Serviço sem resposta aparecia no painel como zero, em verde. Agora aparece como desconhecido.
- Uma atualização com falha apagava o texto que a pessoa estava digitando.
- No celular, a página passava da largura da tela, e um aviso cobria uma doca.

### Teste: `scripts/test.sh --keep-data`, sobre os dados de uma instalação em uso (2026-12-31, das 18:43 às 19:01)

A rodada completa reprovou em 2 verificações. Todas as outras passaram:

```text
====================== 45 passed, 154 deselected in 2.63s ======================
[18:43:24]    ok: pytest static
[18:43:25]    ok: exatamente os 6 tópicos do catálogo
===================== 21 passed, 178 deselected in 14.92s ======================
[18:43:45]    ok: pytest infra
=========== 5 failed, 46 passed, 148 deselected in 498.70s (0:08:18) ===========
[18:52:08]    FALHOU: pytest acceptance
=========== 1 failed, 64 passed, 134 deselected in 221.37s (0:03:41) ===========
[18:55:53]    FALHOU: pytest security
============================== 12 passed in 0.68s ==============================
[18:55:55]    ok: pytest web
[18:55:56]    ok: só web, bff e Keycloak, e só em 127.0.0.1
[18:56:49]    ok: nenhuma leitura nem chegada perdida com os serviços parados
[18:58:16]    ok: quarentena aplicada depois da volta do estoque, sem perda
[19:01:02]    ok: cena completa no navegador
[19:01:44]    ok: comportamento do painel
[19:01:47]    ok: logs sem segredo
[19:01:51]    ok: sem emulação
[19:01:57] 2 verificação(ões) falharam
```

As causas estavam nos testes, não nos serviços:

- 2 testes de pedidos: faltava uma importação;
- 3 testes de estoque: supunham que nenhum lote tinha sido reprovado antes. Na nova rodada, um quarto teste mostrou a mesma suposição;
- varredura de portas: com a máquina ocupada, portas demoravam a responder. Agora a varredura repete a pergunta e só termina quando cada porta abriu ou recusou.

Só os arquivos corrigidos foram executados de novo, não a rodada inteira:

```text
acceptance/test_orders.py                          8 passed
acceptance/test_inventory.py                       8 passed in 94.24s
security/test_security.py -k ports_are_open       11 passed, 35 deselected in 126.66s
```

### Memória

No fim da rodada, 1385 MiB em uso (`docker stats`), com o pátio em 14 de 48 MiB. A soma dos limites do compose é de 2688 MiB ([0002](decisoes/0002-orcamento-de-memoria.md)).

## Etapa 9, parte 1: sem API de temperatura (2026-12-31)

### Feito

- Saiu a consulta ao serviço público de meteorologia, com a rede `egress` que existia só para ela ([0022](decisoes/0022-sem-api-de-temperatura.md)). O ambiente em volta do galpão simulado passou a 27 °C fixos.
- `scripts/check-compose.sh` ganhou a regra 4: fora `web`, `bff` e Keycloak, todo serviço fica só em rede interna. Conferida nos dois sentidos: o `compose.yaml` antigo, com a rede `egress`, reprova com `check-compose: 1 falha(s)`; o novo passa.
- `scripts/up.sh` e `scripts/test.sh` sempre completam o `.env` com as chaves que faltam. Antes, quem já tinha um `.env` ficava sem as chaves das etapas novas.

### Teste: saída real de `scripts/test.sh`, a partir de dados limpos (2026-12-31, das 16:49 às 17:11)

```text
[16:49:34]    ok: check-compose
====================== 34 passed, 129 deselected in 0.50s ======================
[16:50:12]    ok: pytest static
[16:57:01]    ok: pilha no ar com dados limpos
====================== 17 passed, 146 deselected in 8.24s ======================
[16:57:12]    ok: pytest infra
================ 40 passed, 123 deselected in 435.07s (0:07:15) ================
[17:04:30]    ok: pytest acceptance
================ 58 passed, 105 deselected in 138.05s (0:02:18) ================
[17:06:50]    ok: pytest security
============================== 10 passed in 0.91s ==============================
[17:06:53]    ok: pytest web
[17:06:53]    ok: só web, bff e Keycloak, e só em 127.0.0.1
[17:07:37]    ok: nenhuma leitura perdida com a telemetria parada
[17:08:48]    ok: quarentena aplicada depois da volta do estoque, sem perda
2 passed in 145.53s (0:02:25)
[17:11:22]    ok: cena completa no navegador
[17:11:23]    1893 linhas de log varridas
[17:11:23]    ok: logs sem segredo
[17:11:26]    ok: sem emulação
[17:11:29] TODOS OS TESTES PASSARAM
```

O gerador de dados do modelo de alerta antecipado usa a constante renomeada, e os testes dele (`ml/test_data.py`) passaram à parte: `4 passed in 0.14s`.

Memória em uso no fim da suíte, por `docker stats`: Keycloak 524,6 de 640 MiB (82%), estoque 132 e pedidos 131,7 de 192 MiB (69%), Redpanda 141,1 de 448 MiB, PostgreSQL 115,8 de 320 MiB. Os demais ficam abaixo de 52% do limite. A soma dos limites do compose continua em 2608 MiB.

## Etapa 7, parte 1: teste de carga da telemetria

- `scripts/load.sh` com `tests/load/test_telemetry_load.py` (marcador `load`, fora do `scripts/test.sh`): os 6 sensores publicam com as próprias credenciais, QoS 1, em degraus de 20 s; o teste confere no banco o que foi gravado e a latência do sensor até a telemetria.
- Saída real (2026-12-23 17:33, Apple A18 Pro, VM do Docker com 6 CPUs):

```text
   60/s: 1200 confirmadas, 1200 gravadas, 0 perdidas; gravação 60.3/s; latência p50 2 ms, p95 9 ms, p99 26 ms, máx 38 ms
  300/s: 6000 confirmadas, 6000 gravadas, 0 perdidas; gravação 300.2/s; latência p50 1 ms, p95 6 ms, p99 11 ms, máx 28 ms
  600/s: 12000 confirmadas, 12000 gravadas, 0 perdidas; gravação 599.6/s; latência p50 1 ms, p95 4 ms, p99 19 ms, máx 90 ms
 1200/s: 24000 confirmadas, 24000 gravadas, 0 perdidas; gravação 1198.6/s; latência p50 0 ms, p95 8 ms, p99 33 ms, máx 107 ms
1 passed in 81.18s
   telemetry: memória 16.02 MiB (limite 64MiB), CPU 23.04%
   postgres: memória 100.7 MiB (limite 320MiB), CPU 23.56%
```

- Rodada exploratória com `LOAD_RATES=2400,4800`:
  - o degrau de 2.400/s terminou com `48000 confirmadas, 34286 gravadas, 13714 perdidas`, gravação de 1658.6/s e latência p95 de 2829 ms;
  - o broker descarta o que passa da fila de 1.000 mensagens por assinante;
  - a rodada foi interrompida no degrau de 4.800/s, porque o gerador em Python não acompanhava.
- Limite conhecido: acima de cerca de 1.600 leituras/s, gravar em lote ou ter mais de uma instância consumindo.
- Pendente na Etapa 7: testes de falha do broker, teste 12 (clone novo e reset), autenticação no Kafka.

## Modo TV, painel com mais recursos e correções de robustez (2026-12-23)

### Feito

- **Modo TV** ([0020](decisoes/0020-modo-tv.md)): a tela `/tv`, só leitura e sem login, mais a rota `GET /tv/snapshot` no BFF, lida com uma conta de serviço de perfil `viewer`. Os serviços passaram a exigir um perfil do painel em toda leitura.
- **Painel:**
  - menu lateral com contadores de quarentena e pedidos retidos, relógio e avatar;
  - na tela Torre, o fluxo do incidente em 6 passos, lido do estado atual dos serviços;
  - em cada câmara, um medidor da temperatura contra a faixa e a curva dos últimos 30 minutos com as leituras gravadas;
  - avisos instantâneos dos eventos do incidente, que nunca capturam clique;
  - resumo por situação em Lotes e Pedidos.
- **Suíte:** `scripts/test.sh` começa de dados limpos. Apaga só os volumes da TORRE e sobe com o seed; `--keep-data` pula esse passo.
- **Modelo de alerta antecipado** ([0021](decisoes/0021-modelo-de-alerta-antecipado.md)): gerador de dados a partir da física do simulador, rede Keras, relatório e registros do TensorBoard, com `scripts/train.sh` e `scripts/tensorboard.sh`. Dependências travadas em `ml/requirements.txt`, resolvidas em contêiner arm64.
- `LICENSE`: todos os direitos reservados.

### Problemas encontrados e corrigidos

- Os testes de aceite dependiam do estado deixado por rodadas anteriores: a cena do navegador reprova um lote, e a lista de pedidos tem limite de 500. Corrigido com a suíte começando de dados limpos.
- Relógio do modo TV renderizado no servidor e no navegador com horários diferentes (erro 418 do React, pego pelo teste no Chromium). Agora o relógio só aparece depois de montado.
- Com a máquina do Docker pausada por alguns minutos, o consumidor Kafka do estoque recebia "Unknown member" ao confirmar o offset e derrubava o serviço inteiro. Agora registra o aviso e segue: a mensagem pode voltar e é ignorada como repetida.
- O cache de token dos testes usava relógio monotônico, que para enquanto a máquina dorme. Agora usa o relógio de parede, o mesmo do `exp` do token.

### Testes: saída real

- `scripts/test.sh` às 15:46, com o modo TV e antes do painel novo:
  - segurança: `58 passed` (inclui os 7 testes do modo TV);
  - painel: `10 passed`;
  - cena completa no navegador: passou;
  - aceite: 4 falhas, todas de estado acumulado de rodadas anteriores (corrigido acima);
  - teste do modo TV no navegador: reprovou pelo erro 418 (corrigido acima).
- `scripts/test.sh` às 16:34, com dados limpos e as correções:
  - estáticos `34 passed`, infraestrutura `17 passed`, aceite `40 passed`.
  - Depois disso, o Docker Desktop fechou no meio dos testes de segurança. O Mac estava sem memória: 8 GB, com 3 GB de swap em uso. O resto da suíte não chegou a rodar.

### Treino do modelo: saída real de `scripts/train.sh` (2026-12-23 17:11, pilha parada)

- Build da imagem com os testes do gerador (4 passed) e treino em 236 s no total.
- Pico de 947 MiB, medido com `docker stats` a cada 5 s (21 amostras), dentro do limite de 1536 MiB.
- Acurácia de teste: 99,8%.
- Falha de refrigeração: 125/125 reconhecidas, mediana de 2 s, antecedência mediana de 36 s sobre a regra, 0 alarme falso.
- Detalhes em `ml/results/relatorio.md`.
- Correção no caminho: o `.dockerignore` não deixava os arquivos de `ml/` entrarem no build.

### Cena no navegador com o painel novo: saída real de `scripts/demo.sh` (2026-12-23 17:30)

```text
[17:28:19] cena completa pelo painel, num navegador de verdade (Chromium em contêiner)
[17:28:23] preparação: 12 quarentena(s) de testes anteriores liberada(s); galpão normal
[17:28:24] 1. O gestor acompanha a Torre ao vivo: câmaras, sensores, quarentenas e pedidos.
[17:28:25] 2. Falha de refrigeração simulada na câmara fria CF-01. A faixa permitida é de 2 a 8 °C.
[17:28:35] 3. A temperatura passou de 8 °C. A excursão só abre depois de 30 s fora da faixa: um pico curto não dispara nada.
[17:29:06] 4. Excursão aberta. O estoque coloca em quarentena os lotes da zona e bloqueia os pedidos que usam esses lotes.
[17:29:06]    12 lote(s) em quarentena e 11 pedido(s) bloqueado(s) pela excursão 9a7305b8-9350-4a48-83b4-225c8034b370
[17:29:06]    imagem: torre-excursao-aberta.png
[17:29:07]    imagem: modo-tv.png
[17:29:07]    imagem: zona-grafico.png
[17:29:07] O gráfico da zona mostra a faixa permitida (verde) e o período fora da faixa (vermelho).
[17:29:08] 5. A refrigeração volta. A excursão encerra depois de 30 s dentro da faixa, e nenhum lote é liberado por isso.
[17:29:58] Excursão encerrada. Os 12 lotes continuam em quarentena: quem decide é a qualidade.
[17:29:59]    imagem: quarentena.png
[17:29:59] 6. A qualidade analisa cada lote com os dados da excursão. Liberar ou reprovar exige justificativa.
[17:29:59] Um lote liberado e outro reprovado, cada um com justificativa, o nome de quem decidiu e o horário.
[17:30:00]    imagem: linha-do-tempo.png
[17:30:00] 7. A linha do tempo da excursão reúne tudo, do sensor à decisão, com quem fez o quê e quando.
[17:30:01]    imagem: auditoria-cadeia-integra.png
[17:30:01] 8. A trilha de auditoria é encadeada por SHA-256: alterar ou apagar um registro é detectado no registro exato.
[17:30:01] TORRE · ambiente de demonstração com dados simulados.
2 passed in 108.54s (0:01:48)
```

- As imagens do README saem dessa mesma execução (`scripts/demo.sh --screenshots`). O vídeo da cena (2 min 17 s, com legendas) sai de `scripts/demo.sh --video`. As duas opções podem ser usadas juntas.
- Correções no roteiro do navegador:
  - o teste do modo TV espera a segunda atualização por até 15 s, em vez de 6 s fixos;
  - as capturas sobem a página até o topo e escondem os avisos só durante a foto. Remover os nós do React por fora quebrava a tela.

### Pendente

- Rodar a suíte inteira de novo com o painel novo, de dados limpos, numa máquina sem falta de memória.

## Etapa 6: painel e cena completa

### Feito

- **Painel em Next.js 16.5.3**, em <http://localhost:3000> ([0019](decisoes/0019-painel.md)):
  - build de produção (`output: standalone`), nunca modo de desenvolvimento;
  - imagem distroless, usuário sem privilégio e sistema de arquivos somente leitura.
- **As 7 telas:**
  - Torre: zonas com temperatura e status, excursões abertas, pedidos bloqueados, sensores sem sinal e eventos ao vivo;
  - Zona: gráfico com a faixa permitida e o período da excursão;
  - Lotes: busca, saldo por posição, validade e status;
  - Quarentena: fila da qualidade com os dados da excursão, liberar ou reprovar com justificativa;
  - Pedidos: status, motivo do bloqueio e reatendimento;
  - Linha do tempo: tudo o que aconteceu numa excursão;
  - Auditoria: busca e verificação da cadeia.
- **Regras de tela:**
  - faixa fixa "Ambiente de demonstração com dados simulados";
  - status sempre com texto e ícone, nunca só com cor;
  - visual sóbrio, sem gradiente, e funciona no celular.
- **Eventos ao vivo por SSE**, com reconexão automática e aviso visível de dado desatualizado depois de 35 s sem notícia do servidor.
- **Botões do simulador só para `manager`:** normal, falha de refrigeração e porta aberta na CF-01, sensor sem sinal e sensor com desvio. O BFF confere o perfil de novo antes de repassar o comando.
- **Segurança do navegador:**
  - CSP com nonce novo a cada requisição, sem `unsafe-inline` e sem `unsafe-eval`;
  - `connect-src` só para o próprio painel e o BFF;
  - o contêiner `web` fica só na rede `edge`, sem rota para banco, Kafka ou APIs internas.
- **8 testes com o marcador `web`** ([`tests/web/test_web.py`](../tests/web/test_web.py)):
  - nonce diferente a cada requisição e presente em todo `<script>`;
  - nenhum sinal de modo de desenvolvimento e nenhum source map servido;
  - a faixa de demonstração está na página;
  - cabeçalhos de segurança em 5 caminhos.

- **Aceite 1, a cena completa num navegador de verdade** ([`tests/e2e/test_scene.py`](../tests/e2e/test_scene.py), com `scripts/demo.sh`):
  - um Chromium sem janela, num contêiner sem root, com sistema de arquivos somente leitura e limite de 736 MiB;
  - o navegador usa os mesmos endereços de uma pessoa nesta máquina (`localhost:3000`, `4000` e `8180`), e nada é relaxado para o teste;
  - a política de segurança (CSP) do painel vale como está: script ou estilo recusado, ou erro na página, reprova a cena;
  - passos: preparo do galpão, login do gestor no Keycloak, falha de refrigeração pelo botão do simulador, faixa e excursão na Torre, gráfico da zona, volta ao normal sem liberar lote, logout, login da qualidade, um lote liberado e outro reprovado com justificativa, linha do tempo com as duas decisões e verificação da cadeia;
  - o passo também entrou no `scripts/test.sh`, depois do aceite 9;
  - com `--video`, a mesma cena grava a tela com legendas em pt-BR.

### Teste: saída real de `scripts/demo.sh` (2026-12-23 15:29)

```text
[15:27:40] cena completa pelo painel, num navegador de verdade (Chromium em contêiner)
[15:27:48] preparação: 0 quarentena(s) de testes anteriores liberada(s); galpão normal
[15:27:49] 1. O gestor acompanha a Torre ao vivo: câmaras, sensores, quarentenas e pedidos.
[15:27:50] 2. Falha de refrigeração simulada na câmara fria CF-01. A faixa permitida é de 2 a 8 °C.
[15:28:02] 3. A temperatura passou de 8 °C. A excursão só abre depois de 30 s fora da faixa: um pico curto não dispara nada.
[15:28:33] 4. Excursão aberta. O estoque coloca em quarentena os lotes da zona e bloqueia os pedidos que usam esses lotes.
[15:28:33]    12 lote(s) em quarentena e 12 pedido(s) bloqueado(s) pela excursão 37a1656b-491f-4385-934d-f3a58c28ab60
[15:28:33] O gráfico da zona mostra a faixa permitida (verde) e o período fora da faixa (vermelho).
[15:28:34] 5. A refrigeração volta. A excursão encerra depois de 30 s dentro da faixa, e nenhum lote é liberado por isso.
[15:29:23] Excursão encerrada. Os 12 lotes continuam em quarentena: quem decide é a qualidade.
[15:29:24] 6. A qualidade analisa cada lote com os dados da excursão. Liberar ou reprovar exige justificativa.
[15:29:25] Um lote liberado e outro reprovado, cada um com justificativa, o nome de quem decidiu e o horário.
[15:29:26] 7. A linha do tempo da excursão reúne tudo, do sensor à decisão, com quem fez o quê e quando.
[15:29:26] 8. A trilha de auditoria é encadeada por SHA-256: alterar ou apagar um registro é detectado no registro exato.
[15:29:26] TORRE · ambiente de demonstração com dados simulados.
1 passed in 106.70s (0:01:46)
```

Memória do navegador: pico de 389 MiB de 736, medido com `docker stats` a cada 3 s durante a cena (27 amostras). A conta do orçamento está em [0002](decisoes/0002-orcamento-de-memoria.md).

### Problemas encontrados e corrigidos

1. **Seletor ambíguo na primeira execução.** "Ao vivo" achava o indicador de conexão e também o título "Eventos ao vivo". O teste passou a pedir o texto exato.
2. **Horário em UTC nos passos.** O contêiner não tinha fuso. O `scripts/demo.sh` passou a usar o fuso da máquina.

## Etapa 5, parte 2: API do painel (BFF)

### Feito

- **BFF em TypeScript com Fastify**, rodando direto no Node 26 com remoção de tipos ([0018](decisoes/0018-api-do-painel.md)):
  - a checagem de tipos e os 11 testes de unidade rodam dentro do build da imagem, que só existe se passarem.
- **Login OIDC com código e PKCE S256 no Keycloak.**
  - Os tokens nunca chegam ao navegador: ficam numa sessão cifrada com AES-256-GCM, num cookie `HttpOnly` e `SameSite=Strict`.
  - O retorno depois do login só aceita caminho do próprio painel, sem redirecionamento aberto.
- **Perfis conferidos no servidor:** `operator` recebe 403 ao liberar lote (aceite 7), e justificativa ausente ou inválida é recusada (aceite 8).
- **Toda tentativa de ação vai à trilha** em `audit.actions.v1`:
  - resultado `ALLOWED`, `DENIED` ou `FAILED`;
  - correlação com o id da excursão, para aparecer na linha do tempo.
- **Bordas:**
  - todo POST exige o `Origin` do painel e o token anti-CSRF;
  - CORS só para o painel;
  - limites de requisição: 600/min no geral, 20/min no login, 60/min nas ações, 30/min no simulador e 10/min na verificação da cadeia.
- **Eventos ao vivo em `/api/events` (SSE):**
  - reenvio dos últimos 1000 eventos a partir do `Last-Event-ID`, e `resync` quando o id é antigo demais;
  - batida a cada 15 s e aviso de sessão expirada;
  - no máximo 3 conexões por sessão e 200 no total;
  - eventos da trilha só para `quality` e `manager`.
- **Testes novos:**
  - 8 de aceite ([`tests/acceptance/test_bff.py`](../tests/acceptance/test_bff.py)): login, leituras, aceites 7 e 8 pelo painel, ações de pedido, simulador só para `manager`, SSE com reenvio e logout;
  - 12 de segurança ([`tests/security/test_bff_security.py`](../tests/security/test_bff_security.py)): 401 em toda rota sem sessão, CORS, `Origin` e CSRF, cookie forjado, tokens fora do navegador, redirecionamento aberto, entradas hostis, limites do SSE e limite de login que não cai com `X-Forwarded-For`;
  - mais 1 de segurança: o painel não alcança a rede interna. O `bff` entrou na varredura de portas e nos testes de saúde.

### Problemas encontrados e corrigidos

1. **O limite de requisições não era aplicado** (falha de segurança real). Um teste de unidade mostrou 25 logins seguidos, todos aceitos. Desde o Fastify 4, a rota é montada no momento em que é declarada, e o plugin de limite atua nesse momento. Como o plugin ainda não tinha carregado, as rotas ficavam sem limite. Agora a montagem espera os plugins antes da primeira rota.
2. **O simulador recusava os ids de sensor** (`cf02-s1`), porque o BFF validava todo alvo como código de zona. A validação passou a aceitar código de zona ou id de sensor, e entrou um teste de unidade.
3. **O catálogo de eventos usa um campo aninhado (`target.id`) como assunto** na ação de usuário, e o teste de contrato lia só campos do primeiro nível. O teste passou a seguir o caminho com pontos.
4. **Memória do `bff`:** de 102 a 104 MiB de 128 depois da carga, com pico de 137 MiB na partida. O limite subiu para 160 MiB ([0002](decisoes/0002-orcamento-de-memoria.md)).

### Teste: saída real de `scripts/test.sh` (2026-12-23 15:18)

```text
[15:07:33] == compose: orçamento de memória e portas
  TOTAL                2608  (teto 3072 MiB, todos os profiles)
[15:07:33]    ok: check-compose
[15:07:34]    ok: buf lint
[15:07:35]    ok: build tests
====================== 34 passed, 118 deselected in 1.15s ======================
[15:07:38]    ok: exatamente os 5 tópicos da Fase 1
====================== 17 passed, 135 deselected in 8.64s ======================
[15:07:51] == aceite (pytest -m acceptance, perfil demo)
================ 39 passed, 113 deselected in 417.51s (0:06:57) ================
[15:14:51] == segurança (pytest -m security): portas internas, tokens, entradas hostis, vazamento em respostas
================ 51 passed, 101 deselected in 123.04s (0:02:03) ================
[15:16:56] == painel (pytest -m web): build de produção, CSP com nonce, cabeçalhos, sem modo de desenvolvimento
============================== 8 passed in 0.36s ===============================
[15:16:58]    ok: só web, bff e Keycloak, e só em 127.0.0.1
[15:17:42]    ok: nenhuma leitura perdida com a telemetria parada
[15:18:50]    ok: quarentena aplicada depois da volta do estoque, sem perda
[15:18:51]    4478 linhas de log varridas
[15:18:51]    ok: logs sem segredo
[15:18:53]    ok: sem emulação
[15:18:55] TODOS OS TESTES PASSARAM
```

### Memória (`docker stats`, fim da suíte)

keycloak 543/640 MiB, redpanda 165/448, orders 160/192, inventory 133/192, postgres 123/320, bff 88/160, web 63/160, simulator 36/64, audit 21/48, telemetry 11/64, mosquitto 4/32. São 1346 MiB em uso e 2608 MiB na soma dos limites com todos os profiles.

### Como testar

```bash
scripts/up.sh && scripts/test.sh
```

O painel fica em <http://localhost:3000>, com os usuários de demonstração do `.env`.

## Etapa 5, parte 1: trilha de auditoria

### Feito

- **Serviço `audit` (Go)**, que consome os 5 tópicos e grava cada evento uma única vez, encadeado por SHA-256 ([0017](decisoes/0017-trilha-de-auditoria.md)):
  - JSON canônico pela RFC 8785;
  - banco só de inserção: o papel `audit_app` tem apenas `INSERT` e `SELECT`, e um gatilho recusa `UPDATE`, `DELETE` e `TRUNCATE` até para o dono da tabela;
  - âncora (número e hash do último registro) no log a cada minuto;
  - mensagem inválida também é registrada, com o texto bruto.
- **API da trilha**, todas as rotas com token:
  - `GET /timeline/{correlationId}`: tudo o que aconteceu numa excursão, para os três perfis;
  - `GET /entries` e `GET /entries/{seq}`: busca e detalhe, só `quality` e `manager`; parâmetro desconhecido recebe 400;
  - `GET /verify`: só `quality` e `manager`, uma verificação por vez. Aponta o primeiro registro quebrado e o tipo do problema: `MISSING`, `ALTERED`, `HASH_REWRITTEN` ou `BROKEN_LINK`.
- **Aceite 10 automatizado**, com 7 testes novos em [`tests/acceptance/test_audit.py`](../tests/acceptance/test_audit.py):
  - o hash recalculado em Python, sem o código Go, confere com o do serviço em 300 registros;
  - o banco recusa alterar a trilha, tanto pelo papel do serviço quanto pelo dono da tabela;
  - registro alterado é apontado no número exato;
  - registro alterado com o hash recalculado também é apontado no número exato;
  - registro apagado é apontado;
  - matriz de perfis;
  - todos os serviços chegam à trilha com quem, o quê, quando, origem e conteúdo.
- **Segurança:** o `audit` entrou na varredura de portas, nos testes de token forjado e de token de serviço, e num teste novo de parâmetros hostis na busca. São 36 testes com o marcador `security`.
- **Testes de unidade Go:** JSON canônico (vetores da RFC 8785, ordem UTF-16, números, recusas), cadeia (cada adulteração achada no registro exato) e ingestão (exemplos dos contratos, extração do ator, mensagens inválidas).

### Problemas encontrados e corrigidos

1. **O pytest de aceite morreu sem mensagem em `test_telemetry.py`**, depois de os arquivos da auditoria, do estoque e dos pedidos passarem. Esse arquivo sozinho passou (8 testes em 259 s, pico de 83 MiB). A causa foi a memória do processo único do pytest somando todos os arquivos: o contêiner de testes subiu de 128 para 192 MiB ([0002](decisoes/0002-orcamento-de-memoria.md)).
2. **O horário dos eventos pode ter de 0 a 9 casas decimais** pelo contrato, e a primeira versão da ingestão exigia exatamente milissegundos. A ingestão passou a aceitar qualquer precisão válida e a gravar em milissegundos.

### Teste: saída real de `scripts/test.sh` (2026-12-23 14:47)

```text
[14:35:43] == compose: orçamento de memória e portas
  TOTAL                2288  (teto 3072 MiB, todos os profiles)
[14:35:43]    ok: check-compose
[14:35:44]    ok: buf lint
[14:35:44]    ok: build tests
====================== 34 passed, 87 deselected in 0.37s =======================
[14:35:46]    ok: exatamente os 5 tópicos da Fase 1
====================== 17 passed, 104 deselected in 8.67s ======================
[14:35:56] == aceite (pytest -m acceptance, perfil demo)
acceptance/test_audit.py .......                                         [ 22%]
================ 31 passed, 90 deselected in 400.83s (0:06:40) =================
[14:42:38] == segurança (pytest -m security): portas internas, tokens, entradas hostis, vazamento em respostas
security/test_security.py ....................................           [100%]
================= 36 passed, 85 deselected in 99.94s (0:01:39) =================
[14:45:46]    ok: só web, bff e Keycloak, e só em 127.0.0.1
[14:46:29]    ok: nenhuma leitura perdida com a telemetria parada
[14:47:39]    ok: quarentena aplicada depois da volta do estoque, sem perda
[14:47:39]    2718 linhas de log varridas
[14:47:39]    ok: logs sem segredo
[14:47:41]    ok: sem emulação
[14:47:43] TODOS OS TESTES PASSARAM
```

**Verificação da cadeia inteira depois da suíte:** 10.648 registros, todos válidos. O tempo foi medido pelo próprio serviço (`durationMs`), em 3 execuções seguidas: 254, 171 e 872 ms. Foram 3 chamadas a `GET /verify`, do contêiner de testes, neste Mac (Apple A18 Pro, VM do Docker com 4 GB) e com a pilha toda no ar.

### Memória (`docker stats`, fim da suíte)

audit 23/48 MiB, inventory 116/192, keycloak 513/640, orders 146/192, postgres 123/320, redpanda 128/448, simulator 43/64, telemetry 12/64, mosquitto 4/32. São 1109 MiB em uso e 2288 MiB na soma dos limites com todos os profiles.

### Como testar

```bash
scripts/up.sh && scripts/test.sh
```

## Camada de segurança (entre as Etapas 4 e 5)

### Feito

- **Nenhuma API interna responde sem token.** Telemetria, estoque e pedidos exigem JWT RS256 do Keycloak, com emissor, público (`torre-bff`), expiração e `sub` conferidos. Outro algoritmo (`none`, HS256 com a chave pública) é recusado. Rota desconhecida também devolve 401, para não revelar quais rotas existem.
- **`/health/live` e `/health/ready` são anônimos e dizem só `UP` ou `DOWN`.** O motivo da falha vai para o log do serviço, não para a resposta.
- **O gRPC do estoque aceita só o serviço de pedidos.** O token vem do Keycloak por credenciais de cliente (cliente `torre-orders`, público `torre-inventory`) e é renovado 30 s antes de expirar. Token de usuário, mesmo de `manager`, recebe `PERMISSION_DENIED`. Esse token de serviço também não abre as APIs do painel.
- **Entrada estrita.** O JSON com campo desconhecido é recusado. Texto com caractere de controle (escape de terminal, byte nulo) é recusado na cidade do pedido e na justificativa da qualidade, que aceita só quebra de linha e tabulação.
- **Redpanda.** O Pandaproxy (8082) e o Schema Registry (8081), que não estavam em uso, ficaram presos ao loopback do contêiner.
- **Simulador sem o cabeçalho `Server`**, que revelava a versão do Python.
- **30 testes com o marcador `security`** ([`tests/security/test_security.py`](../tests/security/test_security.py)):
  - varredura das 65.535 portas TCP de cada contêiner, comparada com uma lista fechada;
  - rede interna sem rota para a internet;
  - toda rota com 401 sem token, inclusive as inexistentes;
  - 9 tokens forjados a partir de um verdadeiro (perfil adulterado, `alg: none` com e sem assinatura, HS256 com a chave pública, `kid` falso, emissor errado, expirado, assinatura truncada, lixo) e 4 cabeçalhos `Authorization` malformados;
  - gRPC com token de usuário e forjado;
  - injeção de SQL nos filtros;
  - corpos hostis (JSON quebrado, não JSON, lista no lugar de objeto, tipo trocado, número gigante, campo desconhecido, 70 KB, 2.000 níveis de aninhamento);
  - caracteres de controle;
  - cabeçalhos gigantes e caminhos estranhos;
  - ids que não são UUID;
  - segredo do simulador.

  Toda resposta é conferida contra marcadores de vazamento: stack trace, SQL, nome do banco e do driver, caminho de arquivo, nome do framework e as palavras `password` e `secret`. Também não pode haver os cabeçalhos `Server`, `X-Powered-By` e `X-AspNet-Version`.
- **Dois passos novos no `scripts/test.sh`, fora dos contêineres:**
  - portas publicadas na máquina: só web, bff e Keycloak, e só em `127.0.0.1`;
  - logs de todos os contêineres sem nenhum valor do `.env` e sem padrão de JWT, `Bearer`, `client_secret=` ou `password=`. O passo imprime só o nome da chave encontrada, nunca o valor.
- **CodeQL** no GitHub Actions (`.github/workflows/codeql.yml`): C#, Go, Python e os próprios workflows, com o conjunto `security-extended` e ações fixadas por SHA.
- **Ameaças:** [`ameacas.md`](ameacas.md) reescrito na parte de APIs internas.
- **Robustez:** [0016](decisoes/0016-processamento-de-dados-e-robustez.md) registra o que já está aplicado no processamento de dados (log de eventos, idempotência, outbox, ordem por partição) e as lacunas.

### Lacuna conhecida

A porta Kafka 9092 e a API de administração do Redpanda (9644) estão abertas na rede interna sem autenticação. O teste lista as duas como exceção nomeada, não como porta liberada. A correção (SASL e ACL por serviço) está prevista para a Etapa 7.

### Problemas encontrados e corrigidos

1. **A varredura de portas achou 8081 e 8082 do Redpanda abertas sem autenticação.** Ficaram presas ao loopback.
2. **O contêiner de testes (128 MiB) foi encerrado por falta de memória na varredura.** A primeira versão criava 65.535 tarefas de uma vez; o evento `oom` apareceu em `docker events`. A varredura passou a usar 400 trabalhadores sobre um iterador.
3. **`/health/ready` devolvia a mensagem de erro interna**, com nome de host e detalhe do banco. Passou a devolver só `DOWN` e registrar o motivo no log.
4. Um `conftest.py` na pasta de segurança encobria o de `tests/base`, e 6 passos falharam na coleta. O arquivo foi removido.

### Teste: saída real de `scripts/test.sh` (2026-12-23 13:14)

```text
[13:14:23] == compose: orçamento de memória e portas
  TOTAL                2176  (teto 3072 MiB, todos os profiles)
[13:14:23]    ok: check-compose
[13:14:23]    ok: buf lint
[13:14:24]    ok: build tests
[13:14:26] == contratos e seed (pytest -m static)
====================== 34 passed, 74 deselected in 0.42s =======================
[13:14:26]    ok: exatamente os 5 tópicos da Fase 1
[13:14:36] == infraestrutura (pytest -m infra)
====================== 17 passed, 91 deselected in 7.85s =======================
[13:14:36] == aceite (pytest -m acceptance, perfil demo)
================ 24 passed, 84 deselected in 398.41s (0:06:38) =================
[13:21:15] == segurança (pytest -m security): portas internas, tokens, entradas hostis, vazamento em respostas
security/test_security.py ..............................                 [100%]
================= 30 passed, 78 deselected in 77.41s (0:01:17) =================
[13:22:34] == segurança: portas publicadas na máquina
   torre-keycloak-1 127.0.0.1:8180->8080/tcp
[13:22:34]    ok: só web, bff e Keycloak, e só em 127.0.0.1
[13:23:15]    ok: nenhuma leitura perdida com a telemetria parada
[13:24:19]    ok: quarentena aplicada depois da volta do estoque, sem perda
[13:24:19] == segurança: nenhum segredo, token ou senha nos logs dos contêineres
[13:24:19]    1032 linhas de log varridas
[13:24:19]    ok: logs sem segredo
[13:24:21]    ok: sem emulação
[13:24:23] TODOS OS TESTES PASSARAM
```

Testes de unidade no build das imagens:

| Imagem | Testes |
| --- | --- |
| Go | `TestVerifier` e `TestRequireAuth` passaram |
| Estoque | 12/12 |
| Pedidos | 31/31 |

Memória (`docker stats --no-stream`, último passo do mesmo `scripts/test.sh`):

| Contêiner | Em uso | Limite |
| --- | --- | --- |
| keycloak | 576 MiB | 640 MiB |
| postgres | 140 MiB | 320 MiB |
| orders | 137 MiB | 192 MiB |
| inventory | 119 MiB | 192 MiB |
| redpanda | 100 MiB | 448 MiB |
| simulator | 42 MiB | 64 MiB |
| telemetry | 12 MiB | 64 MiB |
| mosquitto | 4 MiB | 32 MiB |
| **Total** | **1131 MiB** | soma dos limites: 2176 MiB (teto 3072) |

O Keycloak usa 90% do limite (era 511 MiB na Etapa 4): os testes de segurança emitem dezenas de tokens. O heap está limitado a 320 MiB. O pico será medido na Etapa 7, antes de mexer no limite.

## Etapa 4: pedidos

### Feito

- **Serviço `orders`** (`services/dotnet/src/Torre.Orders`, .NET 10):
  - ciclo `CREATED → RESERVED → PICKING → READY → SHIPPED`, mais `BLOCKED` e `CANCELLED`, com histórico só de inserção;
  - reserva FEFO feita pelo estoque via gRPC, na criação e por um laço que repete se o estoque estiver fora do ar;
  - 15 pedidos do seed carregados uma única vez;
  - bloqueio pelo evento `QuarantineApplied`, só dos pedidos com alocação no lote e posição afetados;
  - volta ao estado anterior quando todas as quarentenas do pedido são liberadas; reprovação mantém o bloqueio;
  - reatendimento pelo operador com outro lote disponível, com o evento `OrderReallocated`;
  - saída confirmada por gRPC: o estoque confere as quarentenas e baixa o saldo na mesma transação, com bloqueio de linha;
  - chave de idempotência por versão do pedido em toda chamada gRPC;
  - API interna com validação de entrada; ações exigem token do usuário com perfil `operator` ou `manager`.
- Regras registradas em [0013](decisoes/0013-pedidos-bloqueio-e-reatendimento.md).
- **30 testes unitários e de contrato** dos pedidos no build da imagem.
- **8 testes de aceite novos**, incluindo os critérios **4** (lado dos pedidos), **5** (100 corridas entre quarentena e saída) e **7** (lado dos pedidos).
- Dockerfile .NET com um alvo final por serviço (`inventory`, `orders`); `orders` no compose (192 MiB) e no Trivy do CI.

### Problemas encontrados e corrigidos

1. **Toda saída do estoque falhava** (defeito da Etapa 3, que não exercitava a saída). O gatilho do livro de movimentações usava `INSERT ... ON CONFLICT`, e o PostgreSQL confere o `CHECK` da linha proposta (saldo negativo) antes de resolver o conflito. A migração `20261223150000` faz a saída só atualizar o saldo existente.
2. **A primeira versão do aceite 5 não provava nada:** a quarentena venceu as 100 rodadas, porque chega pelo Kafka mais rápido que a saída (HTTP, token e gRPC). Agora a saída dispara primeiro e a excursão vem de 0 a 63 ms depois. Resultado medido numa execução isolada: a saída venceu 90 vezes (todas marcadas `SHIPPED_DURING_EXCURSION`) e a quarentena venceu 10 (nada saiu). O teste exige os dois desfechos.
3. Teste de idempotência contava eventos publicados antes de começar a observar (a outbox é assíncrona). O filtro passou a olhar só as transições de e para `BLOCKED`.

### Teste: saída real de `scripts/test.sh` (2026-12-23 12:50)

```text
[12:50:54] == compose: orçamento de memória e portas
[12:50:54]    ok: check-compose
[12:50:54] == protobuf: buf lint
[12:50:55]    ok: buf lint
[12:50:55] == imagem de testes
[12:50:56]    ok: build tests
[12:50:56] == contratos e seed (pytest -m static)
====================== 34 passed, 44 deselected in 0.36s =======================
[12:50:57]    ok: pytest static
[12:50:57] == tópicos no Redpanda
[12:50:57]    ok: exatamente os 5 tópicos da Fase 1
[12:50:57]    ok: criação automática de tópicos desligada
[12:50:57]    ok: audit.actions.v1: delete (sem compaction) e retenção de 7 dias
[12:50:57]    ok: dlq.v1: delete (sem compaction) e retenção de 7 dias
[12:50:58]    ok: inventory.events.v1: delete (sem compaction) e retenção de 7 dias
[12:50:58]    ok: orders.events.v1: delete (sem compaction) e retenção de 7 dias
[12:50:58]    ok: telemetry.events.v1: delete (sem compaction) e retenção de 7 dias
[12:50:58] == infraestrutura (pytest -m infra)
====================== 17 passed, 61 deselected in 7.15s =======================
[12:51:06]    ok: pytest infra
[12:51:06] == aceite (pytest -m acceptance, perfil demo)
================ 24 passed, 54 deselected in 396.42s (0:06:36) =================
[12:58:43]    ok: pytest acceptance
[12:58:43] == telemetria: SIGTERM sem perder leitura
======================= 1 passed, 77 deselected in 0.39s =======================
[12:59:23]    ok: nenhuma leitura perdida com a telemetria parada
[12:59:23] == estoque parado durante a excursão (aceite 9)
====================== 1 passed, 77 deselected in 41.10s =======================
======================= 1 passed, 77 deselected in 0.73s =======================
[13:00:27]    ok: quarentena aplicada depois da volta do estoque, sem perda
[13:00:28] == arquitetura das imagens em execução (arm64)
[13:00:28]    ok: sem emulação
[13:00:28] == consumo de memória (docker stats)
[13:00:31] TODOS OS TESTES PASSARAM
```

Memória (`docker stats --no-stream`, último passo do mesmo `scripts/test.sh`):

| Contêiner | Em uso | Limite |
| --- | --- | --- |
| keycloak | 511 MiB | 640 MiB |
| redpanda | 170 MiB | 448 MiB |
| orders | 133 MiB | 192 MiB |
| inventory | 116 MiB | 192 MiB |
| postgres | 110 MiB | 320 MiB |
| simulator | 44 MiB | 64 MiB |
| telemetry | 9 MiB | 64 MiB |
| mosquitto | 6 MiB | 32 MiB |
| **Total** | **1098 MiB** | soma dos limites: 2176 MiB (teto 3072) |

Trivy (`aquasec/trivy:0.77.0`, HIGH e CRITICAL com correção disponível): `torre/inventory:local` e `torre/orders:local` sem achados (código de saída 0).

## Etapa 3: estoque

### Feito

- **Serviço `inventory`** (`services/dotnet/src/Torre.Inventory`, .NET 10):
  - produtos, lotes, posições e saldos carregados do seed uma única vez;
  - razão de movimentações só de inserção, com o saldo mantido por gatilho e sem valor negativo;
  - quarentena automática de todo o saldo da zona quando a excursão abre, com o evento `QuarantineApplied`;
  - registro `SHIPPED_DURING_EXCURSION` quando um lote saiu entre a primeira leitura fora da faixa e o bloqueio;
  - decisão da qualidade com o token do próprio usuário, perfil `quality` e justificativa obrigatória ([0012](decisoes/0012-decisao-da-qualidade-no-estoque.md));
  - servidor gRPC `StockService` (reserva FEFO, liberação e baixa com bloqueio de linha), usado pelos pedidos na Etapa 4;
  - consumidor idempotente, fila de mensagens mortas e outbox transacional.
- **Biblioteca comum** `Torre.Messaging`: envelope CloudEvents, outbox, consumidor idempotente com DLQ, validação de contrato, saúde.
- **12 testes unitários e de contrato** rodam no build da imagem.
- **8 testes de aceite novos** (critérios 4, 6, 7, 8 e 11, mais DLQ e liberação) e o **teste 9**: estoque parado com SIGTERM durante a excursão, quarentena aplicada na volta.

### Problemas encontrados e corrigidos

1. A auditoria do NuGet barrou o build: o `Microsoft.Bcl.Cryptography` 10.0.2, trazido pelo JwtBearer, tem o GHSA-jhxf-6qff-p2jg. A versão 10.0.16 foi fixada pela pinagem transitiva central ([0001](decisoes/0001-versoes.md)).
2. **Memória:** o serviço subiu com pico de 139 MiB num limite de 160 MiB. O limite foi para 192 MiB, em vez de desligar o W^X do .NET ([0002](decisoes/0002-orcamento-de-memoria.md)).
3. **`GET /lots` respondia 500:** as datas vinham do banco como `date` e o código esperava `DateTime`. Corrigido no estoque e no serviço gRPC.
4. **Aviso `libgssapi_krb5`:** o Npgsql tentava Kerberos, que a imagem não tem. O GSS foi desligado na conexão.

### Teste: saída real de `scripts/test.sh` (2026-12-23 12:19)

```text
[12:20:19] == compose: orçamento de memória e portas
[12:20:19]    ok: check-compose
[12:20:19] == protobuf: buf lint
[12:20:20]    ok: buf lint
[12:20:20] == imagem de testes
[12:20:21]    ok: build tests
[12:20:21] == contratos e seed (pytest -m static)
====================== 34 passed, 36 deselected in 0.38s =======================
[12:20:23]    ok: pytest static
[12:20:23] == tópicos no Redpanda
   tópicos: audit.actions.v1 dlq.v1 inventory.events.v1 orders.events.v1 telemetry.events.v1
[12:20:23]    ok: exatamente os 5 tópicos da Fase 1
   auto_create_topics_enabled: false
[12:20:23]    ok: criação automática de tópicos desligada
[12:20:23]    ok: audit.actions.v1: delete (sem compaction) e retenção de 7 dias
[12:20:24]    ok: dlq.v1: delete (sem compaction) e retenção de 7 dias
[12:20:24]    ok: inventory.events.v1: delete (sem compaction) e retenção de 7 dias
[12:20:24]    ok: orders.events.v1: delete (sem compaction) e retenção de 7 dias
[12:20:24]    ok: telemetry.events.v1: delete (sem compaction) e retenção de 7 dias
[12:20:24] == infraestrutura (pytest -m infra)
====================== 17 passed, 53 deselected in 7.19s =======================
[12:20:32]    ok: pytest infra
[12:20:32] == aceite (pytest -m acceptance, perfil demo)
================ 16 passed, 54 deselected in 353.06s (0:05:53) =================
[12:26:26]    ok: pytest acceptance
[12:26:26] == telemetria: SIGTERM sem perder leitura
[12:26:27]    telemetria parada com SIGTERM às 2026-12-23T15:26:27.153+00:00; o simulador continua publicando por 12 s
======================= 1 passed, 69 deselected in 0.33s =======================
[12:27:07]    ok: nenhuma leitura perdida com a telemetria parada
[12:27:07] == estoque parado durante a excursão (aceite 9)
[12:27:08]    estoque parado com SIGTERM; a câmara CF-01 vai esquentar com ele parado
====================== 1 passed, 69 deselected in 40.97s =======================
======================= 1 passed, 69 deselected in 0.55s =======================
[12:28:10]    ok: quarentena aplicada depois da volta do estoque, sem perda
[12:28:11] == arquitetura das imagens em execução (arm64)
[12:28:12]    ok: sem emulação
[12:28:12] == consumo de memória (docker stats)
NAME                MEM USAGE / LIMIT   MEM %
torre-inventory-1   114.9MiB / 192MiB   59.85%
torre-keycloak-1    526.5MiB / 640MiB   82.26%
torre-mosquitto-1   5.406MiB / 32MiB    16.89%
torre-postgres-1    92.89MiB / 320MiB   29.03%
torre-redpanda-1    240.9MiB / 448MiB   53.78%
torre-simulator-1   37.43MiB / 64MiB    58.48%
torre-telemetry-1   13MiB / 64MiB       20.32%
[12:28:13] TODOS OS TESTES PASSARAM
```

Trivy na imagem `torre/inventory:local`, com o mesmo comando do CI: 0 HIGH/CRITICAL (`trivy exit=0`).

### Memória

Medida com `docker stats` (tabela acima): **1031 MiB em uso**. A soma dos limites, com todos os profiles, é de 1984 MiB. O estoque usa 115 de 192 MiB depois dos testes.

## Etapa 2: telemetria e simulador

### Feito

- **Simulador** (`services/simulator`, Python 3.15):
  - galpão fictício com física simples: câmaras frias que trocam calor com o ambiente e zona seca que acompanha a temperatura externa;
  - 6 sensores, cada um com a própria credencial MQTT, publicando a cada 2 s com QoS 1;
  - falhas sob comando: `normal`, `cooling-failure`, `door-open`, `sensor-offline` e `sensor-drift`, por uma API interna protegida por segredo (`scripts/sim.sh`);
  - temperatura externa real do boletim METAR, com reserva sem internet ([0009](decisoes/0009-dados-publicos-reais.md));
  - 8 testes da física rodam dentro do build da imagem.
- **Telemetria** (`services/go/cmd/telemetry`, Go 1.27):
  - consumo MQTT com sessão persistente e confirmação manual só depois de gravar;
  - leituras numa hypertable do TimescaleDB, consultas com `time_bucket`;
  - validação de cada mensagem (identificador do tópico, faixa física, horário), com as recusas gravadas;
  - excursão, `NO_SIGNAL`, divergência e calibração vencida pelas regras de [0011](decisoes/0011-regras-da-telemetria.md);
  - outbox transacional para `telemetry.events.v1`, com um único publicador por trava consultiva;
  - API interna (`/zones`, `/zones/{code}/readings`, `/excursions`, `/stats`) e `/health/live` e `/health/ready`;
  - 12 testes unitários e de contrato rodam dentro do build da imagem.
- **Migrações** com o `dbmate` (contêiner `migrate`, roda e sai).
- **Testes de aceite** (`tests/acceptance`): 8 cenários contra a pilha no ar e o teste de reinício com SIGTERM.
- **CI**: a subida completa passou a rodar também os testes de aceite, e o Trivy passou a varrer as imagens da telemetria e do simulador.
- **Decisões**: [0009](decisoes/0009-dados-publicos-reais.md) (dados públicos reais), [0010](decisoes/0010-kafka-sem-compressao.md) (Kafka sem compressão) e [0011](decisoes/0011-regras-da-telemetria.md) (regras da telemetria).

### Problemas encontrados e corrigidos

1. **Eventos ilegíveis para outro cliente Kafka.** O cliente Go comprime com snappy por padrão, e o leitor dos testes não abria as mensagens. A compressão foi desligada, também porque o Event Hubs Standard não aceita lote comprimido ([0010](decisoes/0010-kafka-sem-compressao.md)).
2. **Horários com microssegundos nos testes** contra valores gravados em milissegundos. Os testes passaram a truncar em milissegundos.
3. **Teste de reinício reprovado sem perda real.** As leituras do período parado chegaram todas, sem buraco na sequência, mas o início da janela vinha do relógio do Mac, cortado em segundos. Uma leitura recebida 0,07 s antes da parada caiu dentro da janela. A janela passou a vir do relógio do simulador, em milissegundos, que é o mesmo que carimba as leituras.
4. **Trivy reprovou as duas imagens novas:**
   - na telemetria, 5 CVEs HIGH em `golang.org/x/net` v0.55.0, dependência indireta do cliente MQTT, resolvidas com a v0.65.0;
   - no simulador, o `setuptools` antigo que vem dentro do `pip`. O `pip` saiu da imagem final.

   Nas duas imagens, o resultado agora é 0 HIGH/CRITICAL com correção disponível ([0008](decisoes/0008-seguranca-das-imagens.md)).
5. **Correção de registro:** a Etapa 1 dizia que todos os contêineres usam sistema de arquivos somente leitura. O Redpanda não usa. O ajuste ficou para a Etapa 7.

### Teste: saída real de `scripts/up.sh` seguido de `scripts/test.sh` (2026-12-23 11:52), com as imagens reconstruídas

```text
[11:52:21] subindo (limites somam até 1664 MiB)
[11:52:42] TORRE no ar
[11:52:42] == compose: orçamento de memória e portas
[11:52:43]    ok: check-compose
[11:52:43] == protobuf: buf lint
[11:52:43]    ok: buf lint
[11:52:43] == imagem de testes
[11:52:43]    ok: build tests
[11:52:43] == contratos e seed (pytest -m static)
====================== 34 passed, 26 deselected in 0.29s =======================
[11:52:45]    ok: pytest static
[11:52:45] == tópicos no Redpanda
   tópicos: audit.actions.v1 dlq.v1 inventory.events.v1 orders.events.v1 telemetry.events.v1
[11:52:45]    ok: exatamente os 5 tópicos da Fase 1
   auto_create_topics_enabled: false
[11:52:45]    ok: criação automática de tópicos desligada
[11:52:45]    ok: audit.actions.v1: delete (sem compaction) e retenção de 7 dias
[11:52:45]    ok: dlq.v1: delete (sem compaction) e retenção de 7 dias
[11:52:45]    ok: inventory.events.v1: delete (sem compaction) e retenção de 7 dias
[11:52:45]    ok: orders.events.v1: delete (sem compaction) e retenção de 7 dias
[11:52:45]    ok: telemetry.events.v1: delete (sem compaction) e retenção de 7 dias
[11:52:45] == infraestrutura (pytest -m infra)
====================== 17 passed, 43 deselected in 7.15s =======================
[11:52:53]    ok: pytest infra
[11:52:53] == aceite (pytest -m acceptance, perfil demo)
================= 8 passed, 52 deselected in 261.84s (0:04:21) =================
[12:01:41]    ok: pytest acceptance
[12:01:41] == telemetria: SIGTERM sem perder leitura
[12:01:41]    telemetria parada com SIGTERM às 2026-12-23T15:01:41.659+00:00; o simulador continua publicando por 12 s
======================= 1 passed, 59 deselected in 0.26s =======================
[12:02:22]    ok: nenhuma leitura perdida com a telemetria parada
[12:02:22] == arquitetura das imagens em execução (arm64)
[12:02:23]    ok: sem emulação
[12:02:23] == consumo de memória (docker stats)
NAME                MEM USAGE / LIMIT   MEM %
torre-keycloak-1    520MiB / 640MiB     81.25%
torre-mosquitto-1   5.16MiB / 32MiB     16.13%
torre-postgres-1    80.25MiB / 320MiB   25.08%
torre-redpanda-1    215.7MiB / 448MiB   48.14%
torre-simulator-1   34.08MiB / 64MiB    53.25%
torre-telemetry-1   13.39MiB / 64MiB    20.92%
[12:02:25] TODOS OS TESTES PASSARAM
test.sh exit=0
```

Trivy nas imagens novas, com o mesmo comando do CI (`--severity HIGH,CRITICAL --ignore-unfixed --exit-code 1`): `torre/telemetry:local trivy exit=0` e `torre/simulator:local trivy exit=0`.

### Memória

Medida com `docker stats` (tabela acima): **869 MiB em uso**. A soma dos limites, com todos os profiles, é de 1792 MiB. A telemetria usa 13 de 64 MiB e o simulador 34 de 64 MiB. O Keycloak (520 de 640 MiB) continua sendo o ponto a vigiar.

### Como testar

1. `scripts/up.sh` e depois `scripts/test.sh`. O resultado esperado é `TODOS OS TESTES PASSARAM`.
2. `scripts/sim.sh cooling-failure CF-01` e `docker compose logs -f telemetry`. A excursão abre depois de 30 s fora da faixa no perfil `demo`.
3. `scripts/sim.sh normal`. A excursão encerra depois de 30 s dentro da faixa, e o log diz que isso não libera lote.
4. `scripts/sim.sh door-open CF-01`: o pico curto não abre excursão.

### Pendências

- Redpanda com sistema de arquivos somente leitura (Etapa 7).

## Etapa 1: base

### Feito

- **`compose.yaml`** com PostgreSQL, Redpanda, criação dos tópicos, Mosquitto, Keycloak e o executor de testes (profile `test`). Em todos os contêineres:
  - limite de memória;
  - nenhum roda como root, com `cap_drop: ALL` e `no-new-privileges`;
  - sistema de arquivos somente leitura, menos no Redpanda (correção registrada na Etapa 2; ajuste na Etapa 7);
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
- **Documentação:** rascunho de [ameacas.md](ameacas.md) e decisões [0007](decisoes/0007-posicoes-e-ordem-de-bloqueio.md) e [0008](decisoes/0008-seguranca-das-imagens.md).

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

Resolvidas depois da etapa:

- CI rodando no GitHub a cada push.
- Fonte de dado público real ([0009](decisoes/0009-dados-publicos-reais.md)).
- Ordem das fases futuras ([0004](decisoes/0004-escopo-depositante-e-nucleo-neutro.md)).

## Etapa 0: verificação e plano

### Feito

- Ambiente verificado: Docker, RAM, disco, portas, arquitetura da VM e swap.
- Versões estáveis atuais consultadas nas fontes oficiais e fixadas ([0001](decisoes/0001-versoes.md)).
- Orçamento de memória por contêiner ([0002](decisoes/0002-orcamento-de-memoria.md)).
- Plano, arquitetura e árvore de pastas ([plano-fase-1.md](plano-fase-1.md)).
- Escopo: uma instalação por empresa (não SaaS), depositante no modelo e núcleo neutro ([0004](decisoes/0004-escopo-depositante-e-nucleo-neutro.md)).
- O script `scripts/check-env.sh`.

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

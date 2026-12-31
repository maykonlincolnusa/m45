# Modelo de ameaças (rascunho, atualizado na Etapa 5)

Demonstração técnica com dados simulados. Este documento cresce a cada etapa e fica completo na Etapa 7. "Já existe" quer dizer que foi implementado **e** tem teste automatizado.

## Ativos

- Integridade das leituras de temperatura e das excursões.
- Integridade do saldo: o que está em quarentena não pode sair.
- A trilha de auditoria.
- As credenciais: banco, MQTT, OIDC e o `.env`.
- Dados de empresas (depositantes, estoque, pedidos, destinos) e de pessoas (usuários e autores de decisões). Aqui são simulados, mas protegidos como se fossem reais ([decisão 0015](decisoes/0015-testes-de-seguranca.md)).

## 1. Sensor falso

Alguém publica leituras se passando por um sensor, para esconder uma excursão ou provocar uma falsa.

| Defesa | Situação |
| --- | --- |
| MQTT sem acesso anônimo | Já existe (`test_mqtt_anonymous_access_is_refused`) |
| Uma credencial por sensor; a ACL só deixa cada sensor publicar no próprio tópico | Já existe (`test_sensor_can_publish_only_to_its_own_topic`) |
| A zona vem do cadastro do sensor no serviço de telemetria, nunca do tópico ou do conteúdo | Já existe (`Ingest.Parse`) |
| O `sensorId` do conteúdo precisa ser o do tópico; conteúdo inválido é recusado e gravado em `rejected_readings` | Já existe (`test_forged_payload_is_rejected_and_recorded`, `TestParseValidatesEveryField`) |
| Horário do sensor adiantado mais de 60 s ou com mais de 24 h é recusado | Já existe (`TestParseValidatesEveryField`) |
| Regra conservadora: um sensor fora da faixa já conta como zona fora; a zona só volta quando os dois estão dentro | Já existe (`TestOneSensorOutKeepsZoneOut`) |
| Dois sensores por zona, com alerta de divergência | Já existe (`test_sensor_drift_raises_a_divergence_alert`) |
| MQTT nunca exposto fora da rede interna (aqui e na Azure) | Já existe (rede `backend` interna; `check-compose.sh`) |

**Limite:** quem obtiver a senha de um sensor consegue falsificar aquele sensor. A divergência com o segundo sensor da zona é a defesa que sobra.

## 2. Mensagem repetida ou fora de ordem

Reentrega do Kafka, reenvio do sensor ou replay malicioso duplicam efeitos.

| Defesa | Situação |
| --- | --- |
| Consumidores idempotentes, com tabela de eventos processados | Já existe no estoque e nos pedidos (`test_04_the_same_message_three_times_has_a_single_effect`, `test_04_the_same_quarantine_three_times_blocks_the_order_once`); a auditoria descarta reentrega pelo id do evento (`test_every_service_reaches_the_trail_with_who_what_when_origin_and_content`) |
| Leituras ordenadas pelo horário do sensor, com o horário de chegada guardado | Já existe (`test_late_and_out_of_order_readings_keep_sensor_time_and_arrival_time`) |
| Leitura duplicada (mesmo sensor e horário) gravada uma vez | Já existe (`test_duplicate_reading_is_stored_once`) |
| Telemetria parada com SIGTERM: o broker guarda o que não foi confirmado e reentrega | Já existe (`test_no_reading_is_lost_while_telemetry_was_stopped`) |
| Chamadas gRPC com chave de idempotência por versão do pedido | Já existe (`test_05_quarantine_and_shipment_at_the_same_time_100_times`) |
| Chave de partição por zona ou pedido, preservando a ordem | Já existe (subject = chave; [decisão 0016](decisoes/0016-processamento-de-dados-e-robustez.md)) |

## 3. Usuário interno

Um operador tenta liberar a quarentena, ou alguém com acesso ao banco altera o histórico.

| Defesa | Situação |
| --- | --- |
| Perfis no token OIDC, conferidos no servidor | Já existe no estoque e nos pedidos, que validam o próprio token do usuário (`test_07_only_quality_can_decide`, `test_07_order_actions_need_operator_or_manager`), e no BFF, antes de chamar o serviço (`test_07_through_the_panel_the_operator_cannot_release_and_the_attempt_is_in_the_trail`) |
| Justificativa obrigatória e uma única decisão por quarentena, garantida também por gatilho no banco | Já existe (`test_08_decision_without_justification_is_refused`, `test_quality_releases_with_justification_once_and_the_decision_is_published`) |
| O fim da excursão não libera lote | Já existe (`test_06_end_of_the_excursion_releases_no_lot`) |
| Um banco por serviço; o papel de um serviço não abre o banco do outro | Já existe (`test_each_service_reaches_only_its_own_database`) |
| Papel do serviço sem DDL | Já existe (`test_app_role_cannot_create_tables`) |
| Auditoria só com `INSERT` e `SELECT`; gatilho recusa `UPDATE`, `DELETE` e `TRUNCATE` até para o dono da tabela | Já existe (`test_audit_role_can_only_insert_and_select`, `test_the_database_refuses_changes_to_the_trail`) |
| Cadeia de hash SHA-256 com `GET /verify`, que aponta o registro exato: alterado, alterado com hash recalculado ou apagado | Já existe (`test_10_altered_record_is_found_at_the_exact_record`, `test_10_altered_record_with_recalculated_hash_is_still_found`, `test_10_deleted_record_is_found`) |
| Hash conferido por uma segunda implementação, independente do serviço | Já existe (`test_python_and_go_compute_the_same_hashes`) |
| Mensagem inválida também entra na trilha: mandar lixo não apaga rastro | Já existe (`TestInvalidMessagesAreKeptOnceWithTheirOrigin`) |

**Limite:** a cadeia de hash torna a adulteração **detectável**, não impossível. Quem controla o banco inteiro pode desligar o gatilho e reescrever a cadeia toda. Mitigação: a cada minuto, o serviço escreve no log o número e o hash do último registro (a âncora). Comparar a cadeia com uma âncora guardada fora do alcance de quem administra o banco revela até a reescrita completa ([0017](decisoes/0017-trilha-de-auditoria.md)).

## 4. Segredo vazado

| Defesa | Situação |
| --- | --- |
| Nenhum segredo no Git; `.env` gerado por script, permissão 600, no `.gitignore` | Já existe |
| gitleaks no histórico inteiro, no CI | Já existe (`.github/workflows/ci.yml`) |
| Segredo diferente por serviço e por sensor | Já existe (24 segredos aleatórios) |
| Rotação: `scripts/reset.sh --new-secrets` | Já existe (apaga os dados da demonstração) |
| Na Azure: Key Vault e identidade gerenciada, sem senha em variável comum | Etapa 8 |

**Limite local:** as senhas ficam em variáveis de ambiente dos contêineres, visíveis para quem tem acesso ao Docker desta máquina. Na Azure isso muda para o Key Vault.

## 5. Cadeia de suprimentos (dependências e CI)

| Defesa | Situação |
| --- | --- |
| Versões exatas; imagens fixadas por digest | Já existe |
| Actions do GitHub fixadas por SHA; gitleaks e Trivy como imagens fixadas por digest | Já existe |
| Trivy no repositório e nas imagens construídas | Já existe ([decisão 0008](decisoes/0008-seguranca-das-imagens.md)) |
| Contêineres sem root, sem capacidades, `no-new-privileges`, sistema de arquivos somente leitura | Já existe em todos os contêineres, menos o somente leitura do Redpanda (Etapa 7) |
| Cliente de teste com *password grant* só no realm de demonstração | Aceito para a demonstração; não existe fora dela |

## 6. Saída para a internet

Nenhum contêiner da TORRE consulta a internet em execução ([decisão 0022](decisoes/0022-sem-api-de-temperatura.md)). Um serviço comprometido não tem para onde enviar dados, e nenhuma resposta externa entra no sistema.

| Defesa | Situação |
| --- | --- |
| Serviços, simulador, bancos e mensageria só na rede `backend`, que é interna | Já existe (compose) |
| Nenhuma rota para fora, conferida a partir de dentro da rede | Já existe (`test_the_backend_network_has_no_route_to_the_internet`) |
| Dado público real entra como arquivo versionado, com fonte e data, revisado antes do commit | Já existe (municípios do IBGE no seed) |

## 7. APIs internas e vazamento de dados

Alguém dentro da rede interna (um contêiner comprometido, por exemplo) tenta ler estoque, pedidos ou leituras, forjar um token, ou arrancar detalhe interno de uma mensagem de erro.

| Defesa | Situação |
| --- | --- |
| Toda rota de `telemetry`, `inventory`, `orders` e `audit` exige token OIDC válido emitido para o painel; só `/health/*` é anônimo; rota inexistente responde 401, igual às protegidas | Já existe (`test_every_route_needs_a_token_and_unknown_routes_look_the_same`) |
| Só RS256, com emissor, audiência e validade conferidos. Recusa token com perfil alterado, `alg none`, HS256 com a chave pública, `kid` ou emissor trocados, validade adulterada e assinatura truncada | Já existe (`test_forged_tokens_are_refused`, `TestVerifier` no Go) |
| O gRPC do estoque aceita só a identidade do serviço de pedidos (credenciais de cliente, audiência própria); usuários e tokens forjados são recusados | Já existe (`test_grpc_accepts_only_the_orders_service`) |
| O token do serviço de pedidos não abre as APIs do painel | Já existe (`test_the_service_token_does_not_open_the_panel_apis`) |
| `/health/ready` anônimo diz só UP ou DOWN; o motivo vai para o log | Já existe (`test_health_is_anonymous_but_says_only_up_or_down`) |
| Entrada estrita: campo desconhecido, tipo trocado, corpo acima de 64 KB, aninhamento profundo, caractere de controle e escape de terminal são recusados com 4xx | Já existe (`test_hostile_bodies_get_a_clean_4xx`, `test_control_characters_and_terminal_escapes_are_refused`) |
| Consultas parametrizadas: injeção SQL não devolve nada além do esperado | Já existe (`test_sql_injection_in_queries_returns_nothing_extra`) |
| Nenhuma resposta revela pilha de exceção, SQL, caminho, versão ou cabeçalho `Server` | Já existe (verificado em todas as respostas dos testes de segurança) |
| Varredura TCP completa (1 a 65535) de cada contêiner: só as portas da lista abrem | Já existe (`test_only_expected_ports_are_open_inside_the_network`). Ela encontrou o proxy HTTP e o registro de esquemas do Redpanda abertos sem autenticação; os dois foram presos ao próprio contêiner |
| Rede interna sem rota para a internet | Já existe (`test_the_backend_network_has_no_route_to_the_internet`) |
| Na máquina, só portas em `127.0.0.1` e só de `web`, `bff` e Keycloak | Já existe (`scripts/test.sh`, lendo as portas publicadas pelo Docker) |
| Nenhum segredo do `.env`, token JWT, `Bearer` ou senha nos logs de nenhum contêiner | Já existe (`scripts/test.sh`, que mostra só o nome da variável encontrada) |
| Controle do simulador com segredo próprio, comparado em tempo constante | Já existe (`test_simulator_control_needs_its_secret`) |
| Análise estática (CodeQL) de C#, Go, Python e dos workflows | Já existe (`.github/workflows/codeql.yml`) |
| **Kafka (9092) e a API de administração do Redpanda (9644) sem autenticação** | **Lacuna conhecida.** Quem está na rede interna consegue publicar e ler tópicos; os testes de aceite usam isso para injetar eventos. Etapa 7: SASL por serviço e ACL por tópico |

**Limite:** um token válido roubado vale até expirar (5 minutos no Keycloak da demonstração). Revogação imediata depende do provedor OIDC.

## 8. Navegador e API do painel

Uma página de outro site tenta agir em nome de quem está logado; um script injetado tenta roubar a sessão; alguém tenta adivinhar senhas, esgotar conexões ao vivo ou desviar o login para outro endereço.

| Defesa | Situação |
| --- | --- |
| Login OIDC com *authorization code* + PKCE S256, `state` e `nonce`; os tokens nunca chegam ao navegador | Já existe (`test_tokens_never_reach_the_browser`, `test_login_gives_each_person_their_profile_and_a_sealed_cookie`) |
| Sessão em cookie cifrado (AES-256-GCM), `HttpOnly` e `SameSite=Strict`; cookie inventado, alterado, truncado ou trocado pelo de login vale 401 | Já existe (`test_the_session_cookie_cannot_be_forged_altered_or_swapped`) |
| Toda mudança exige a origem do painel e o token antifalsificação da própria sessão; formulário de outro site é recusado | Já existe (`test_a_change_needs_the_panel_origin_and_this_sessions_anti_forgery_token`) |
| CORS só para a origem do painel; origem `null` sem resposta | Já existe (`test_cors_answers_only_the_panel_origin`) |
| Sem sessão, toda rota `/api` responde 401, inclusive as inexistentes e o SSE | Já existe (`test_without_a_session_every_api_route_is_401_and_unknown_routes_look_the_same`) |
| Retorno depois do login só para um caminho do próprio painel | Já existe (`test_no_open_redirect_after_login`, 4 variações) |
| Entrada validada na borda; erro com texto fixo, sem detalhe interno; cabeçalhos de segurança em toda resposta | Já existe (`test_errors_and_hostile_input_reveal_nothing`) |
| Limite de tentativas de login por IP; `X-Forwarded-For` forjado não zera o limite | Já existe (`test_login_attempts_are_limited_and_forwarded_headers_do_not_reset_the_limit`) |
| No máximo 3 conexões ao vivo por sessão e 200 no total; cliente lento é desligado | Já existe (`test_live_stream_needs_a_session_and_each_session_gets_at_most_three`) |
| Eventos da trilha ao vivo só para qualidade e gestão | Já existe (`test_live_events_reach_the_panel_with_reconnection_and_audit_events_only_reach_auditors`) |
| Toda tentativa de ação, permitida, negada ou com falha, vai para a trilha | Já existe (`test_07_through_the_panel_...`, `test_08_through_the_panel_...`, `test_order_actions_need_operations_and_every_attempt_is_recorded`) |

**Limites** ([0018](decisoes/0018-api-do-painel.md)):
- Um cookie copiado antes do logout vale até o token de acesso expirar (no máximo 5 minutos na demonstração), porque a sessão não fica guardada no servidor.
- Os limites de requisição são contados por processo.
- No compose local, o cookie não é `Secure`, porque tudo roda em `http://localhost`. Fora daqui, `COOKIE_SECURE=true` é o padrão.

## 9. Modo TV sem login

A TV da parede não tem login ([0020](decisoes/0020-modo-tv.md)). Alguém pode tentar usar essa rota aberta para ver o que não devia, para mudar alguma coisa ou para derrubar os serviços com muitas leituras.

| Defesa | Situação |
| --- | --- |
| O resumo só tem zonas, temperaturas, status e contadores. Cada campo é montado de novo no BFF e conferido contra os valores reais de lotes, pedidos, posições, depositantes, sensores e caminhões | Já existe (`test_the_snapshot_carries_only_zones_temperatures_statuses_and_counters`) |
| Nenhum parâmetro aceito; outros métodos e caminhos estranhos não respondem 200 nem revelam detalhe | Já existe (`test_the_snapshot_refuses_parameters_other_methods_and_odd_paths`) |
| Sem cookie, sem cache, CORS só para o painel | Já existe (`test_the_snapshot_sets_no_cookie_is_not_cached_and_cors_only_for_the_panel`) |
| Uma leitura dos serviços a cada 3 s para todas as telas, e no máximo 120 requisições por minuto por endereço | Já existe (teste de unidade do BFF e `test_the_snapshot_has_a_request_limit`) |
| O perfil `viewer` é só da conta de serviço do BFF, que o BFF recusa usar se ela vier com perfil do painel | Já existe (`test_the_viewer_profile_belongs_only_to_the_bff_service_account`) |
| Com `viewer`, os serviços permitem cinco leituras, uma por serviço, e respondem 403 a todo o resto, inclusive ações, trilha de auditoria e gRPC | Já existe (`test_the_viewer_token_reads_five_things_and_nothing_else`) |
| Um token, mesmo válido, não abre a API do painel, que só aceita o cookie de sessão | Já existe (`test_the_viewer_token_does_not_open_the_panel_api`) |
| A tela não tem formulário, campo, botão ou link, não cria cookie e só pede o resumo | Já existe (`test_the_tv_mode_page_has_no_control_and_the_same_protections`, `test_02_tv_mode_without_login`) |

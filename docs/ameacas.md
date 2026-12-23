# Modelo de ameaças (rascunho, atualizado na Etapa 2)

Demonstração técnica com dados simulados. Este documento cresce a cada etapa e fica completo na Etapa 7. "Já existe" quer dizer que foi implementado **e** tem teste automatizado.

## Ativos

- Integridade das leituras de temperatura e das excursões.
- Integridade do saldo: o que está em quarentena não pode sair.
- A trilha de auditoria.
- As credenciais: banco, MQTT, OIDC e o `.env`.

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
| Consumidores idempotentes, com tabela de eventos processados | Já existe no estoque (`test_04_the_same_message_three_times_has_a_single_effect`); pedidos e auditoria nas Etapas 4 e 5 |
| Leituras ordenadas pelo horário do sensor, com o horário de chegada guardado | Já existe (`test_late_and_out_of_order_readings_keep_sensor_time_and_arrival_time`) |
| Leitura duplicada (mesmo sensor e horário) gravada uma vez | Já existe (`test_duplicate_reading_is_stored_once`) |
| Telemetria parada com SIGTERM: o broker guarda o que não foi confirmado e reentrega | Já existe (`test_no_reading_is_lost_while_telemetry_was_stopped`) |
| Chamadas gRPC com chave de idempotência | Etapa 4 (contrato já define `idempotency_key`) |
| Chave de partição por zona ou pedido, preservando a ordem | Contrato pronto (subject = chave) |

## 3. Usuário interno

Um operador tenta liberar a quarentena, ou alguém com acesso ao banco altera o histórico.

| Defesa | Situação |
| --- | --- |
| Perfis no token OIDC, conferidos no servidor | Já existe no estoque, que valida o próprio token do usuário (`test_07_only_quality_can_decide`); no BFF, Etapa 5 |
| Justificativa obrigatória e uma única decisão por quarentena, garantida também por gatilho no banco | Já existe (`test_08_decision_without_justification_is_refused`, `test_quality_releases_with_justification_once_and_the_decision_is_published`) |
| O fim da excursão não libera lote | Já existe (`test_06_end_of_the_excursion_releases_no_lot`) |
| Um banco por serviço; o papel de um serviço não abre o banco do outro | Já existe (`test_each_service_reaches_only_its_own_database`) |
| Papel do serviço sem DDL | Já existe (`test_app_role_cannot_create_tables`) |
| Auditoria só com `INSERT` e `SELECT` | Já existe (`test_audit_role_can_only_insert_and_select`) |
| Cadeia de hash SHA-256 com `GET /verify` | Etapa 5 (aceite 10) |

**Limite:** a cadeia de hash torna a adulteração **detectável**, não impossível. Quem controla o banco inteiro pode reescrever a cadeia toda. Mitigação possível no futuro: publicar periodicamente o hash mais recente fora do banco.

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

## 6. Dado externo (temperatura pública)

O simulador lê a temperatura externa de um boletim meteorológico público ([decisão 0009](decisoes/0009-dados-publicos-reais.md)).

| Defesa | Situação |
| --- | --- |
| A resposta é tratada como dado não confiável: formato conferido e faixa plausível (-10 °C a 50 °C) | Já existe (`test_rejects_untrusted_shapes`) |
| Só o simulador tem saída para a internet (rede `egress`); os serviços de negócio não têm | Já existe (compose) |
| Sem resposta, vale o último valor ou 27 °C marcado como "reserva"; nada para | Já existe |
| O dado externo só muda a física simulada, nunca uma regra de negócio | Já existe |

## 7. APIs internas

As APIs de `telemetry` e do simulador não têm autenticação de usuário: ficam só na rede interna `backend`, e o BFF é o único cliente previsto (Etapa 5). O controle do simulador exige um segredo próprio (`SIMULATOR_CONTROL_SECRET`), comparado em tempo constante. Na Azure, as APIs internas ficam sem entrada pública.

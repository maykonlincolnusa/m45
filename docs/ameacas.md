# Modelo de ameaças (rascunho da Etapa 1)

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
| A zona vem do cadastro do sensor no serviço de telemetria, nunca do tópico ou do conteúdo | Etapa 2 |
| Dois sensores por zona, com alerta de divergência | Etapa 2 |
| MQTT nunca exposto fora da rede interna (aqui e na Azure) | Já existe (rede `backend` interna; `check-compose.sh`) |

**Limite:** quem obtiver a senha de um sensor consegue falsificar aquele sensor. A divergência com o segundo sensor da zona é a defesa que sobra.

## 2. Mensagem repetida ou fora de ordem

Reentrega do Kafka, reenvio do sensor ou replay malicioso duplicam efeitos.

| Defesa | Situação |
| --- | --- |
| Consumidores idempotentes, com tabela de eventos processados | Etapas 2 a 5 (teste de aceite 4) |
| Leituras ordenadas pelo horário do sensor, com o horário de chegada guardado | Etapa 2 |
| Chamadas gRPC com chave de idempotência | Etapa 4 (contrato já define `idempotency_key`) |
| Chave de partição por zona ou pedido, preservando a ordem | Contrato pronto (subject = chave) |

## 3. Usuário interno

Um operador tenta liberar a quarentena, ou alguém com acesso ao banco altera o histórico.

| Defesa | Situação |
| --- | --- |
| Perfis no token OIDC, conferidos no servidor | Perfis no token: já existe. Checagem no BFF: Etapa 5 (aceite 7) |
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
| Contêineres sem root, sem capacidades, `no-new-privileges`, sistema de arquivos somente leitura | Já existe nos 4 serviços de infraestrutura |
| Cliente de teste com *password grant* só no realm de demonstração | Aceito para a demonstração; não existe fora dela |

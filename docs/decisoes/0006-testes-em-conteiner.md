# 0006. Como os testes rodam

- Data: 2026-12-23 (Etapa 0)
- Situação: aceita

## Contexto

No host só existem Docker e Git. Os 12 testes de aceite precisam de MQTT, Kafka, PostgreSQL, OIDC e, em dois casos, de parar e religar contêineres.

## Decisão

- **Unidade:** dentro do build de cada imagem (`docker build --target test`), sem SDK no host.
- **Contrato:** cada produtor valida seus exemplos contra `contracts/events/` na própria linguagem. Os consumidores leem os mesmos exemplos. O `buf lint` e o `buf breaking` cuidam do protobuf. Tudo isso roda no CI.
- **Aceite:** `tests/acceptance` (pytest) roda num contêiner do profile `test`, ligado à rede do compose. Ele fala com o BFF, as APIs internas, o MQTT e o PostgreSQL.
- **Testes que param serviços** (9: parar o inventory; 12: subir do zero) são orquestrados pelo `scripts/test.sh` no host, com `docker compose stop/start` entre fases do pytest. O contêiner de teste **não** recebe o socket do Docker.
- **Testcontainers não é usado:** exigiria o socket do Docker dentro do contêiner e memória extra.
- **Testes pesados:**
  - a concorrência (100 repetições) roda localmente e no CI;
  - a carga MQTT e o Trivy rodam no CI e, localmente, só se couberem no orçamento.
  - Se algo não couber nos 8 GB, aviso e proponho CI ou Codespaces, sem reduzir o teste.

## Em que etapa cada teste de aceite fica automatizado

| Teste | Etapa |
| --- | --- |
| 2. Pico curto não abre excursão | 2 |
| 3. Sensor desligado vira `NO_SIGNAL` | 2 |
| 4. Mensagem entregue 3 vezes, um efeito | 3 (e de novo em 4 e 5) |
| 6. Fim da excursão não libera lote | 3 |
| 8. Liberação sem justificativa é recusada | 3 (API) e 5 (BFF) |
| 9. Parar o inventory durante a excursão | 3 |
| 11. Lote em outra zona continua disponível | 3 |
| 5. Quarentena e saída simultâneas, 100 vezes | 4 |
| 7. `operator` recebe 403 | 5 |
| 10. Adulteração de auditoria detectada | 5 |
| 1. Cena completa de ponta a ponta | 6 |
| 12. Reset e subida do zero em clone novo | 7 (conferido desde a 1) |

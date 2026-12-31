# 0003. Um servidor PostgreSQL, um banco e dois papéis por serviço

- Data: 2026-12-23 (Etapa 0)
- Situação: aceita

## Contexto

O projeto pede um servidor PostgreSQL com um banco e um usuário por serviço, e o TimescaleDB (`-oss`) só no banco de telemetria. Rodar dois servidores (um PG puro e um com TimescaleDB) custaria uns 150 MiB a mais.

## Decisão

- **Um servidor** com a imagem `timescale/timescaledb:2.24.0-pg18-oss`. A extensão é criada **apenas** no banco `telemetry`. Nos outros bancos ela não existe.
- Bancos: `inventory`, `orders`, `telemetry`, `yard`, `alerts`, `audit`, `keycloak`.
- Dois papéis por serviço:
  - `<serviço>_owner`: dono do schema, usado só pelas migrações.
  - `<serviço>_app`: usado pelo serviço em execução, só com permissão de manipular dados.
- `CONNECT` em cada banco é revogado de `PUBLIC` e concedido só aos papéis daquele serviço. Assim, nenhum serviço consegue abrir o banco do outro, e isso é garantido pelo banco, não pela boa vontade do código.
- Garantias no banco:
  - `audit_app` tem só `INSERT` e `SELECT` na trilha.
  - No inventory, `inventory_app` tem só `INSERT` e `SELECT` no livro de movimentações, que portanto só recebe inserção.
  - O saldo nunca fica negativo por `CHECK` e por bloqueio de linha na baixa.
- Os bancos e papéis são criados por um contêiner que roda e sai (`db-init`), a cada subida, antes das migrações. Ele cria só o que falta e não altera o que existe. Até a Etapa 8, isso ficava num script que o PostgreSQL só executa na primeira subida, e uma instalação existente não ganhava o banco de um serviço novo.
- Migrações em SQL puro, por serviço, aplicadas pelo contêiner `migrate` (dbmate) antes dos serviços subirem. Na Azure, o mesmo contêiner vira um Container Apps Job.
- O superusuário só é usado na criação dos bancos e no teste de aceite 10 (alterar um registro de auditoria como administrador).
- TimescaleDB: só `create_hypertable` e `time_bucket`. Resumo por minuto, se precisar, fica numa tabela própria gravada pelo serviço de telemetria.

## Consequências

- Um ponto único de falha local, aceitável numa demonstração. Na Azure, vira um Flexible Server com os mesmos bancos e papéis.
- O Keycloak usa o mesmo servidor, com banco e usuário próprios.

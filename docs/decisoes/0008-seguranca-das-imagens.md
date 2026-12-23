# 0008. Segurança das imagens e política do Trivy

- Data: 2026-12-23 (Etapa 1)
- Situação: aceita

## Contexto

A imagem `timescale/timescaledb:2.24.0-pg18-oss`, fixada para empatar com a Azure ([0001](0001-versoes.md)), é de janeiro de 2026. O Trivy 0.77.0 achou nela 72 vulnerabilidades HIGH/CRITICAL no Alpine e outras 107 em três binários Go (`gosu`, `timescaledb-tune` e `timescaledb-parallel-copy`). No Keycloak 26.8.4, achou 7 HIGH (Java e NSS da base Red Hat), todas ainda sem correção publicada.

## Decisão

1. **Imagem derivada do PostgreSQL** (`infra/postgres/Dockerfile`):
   - `apk upgrade` dos pacotes do sistema;
   - remoção dos binários que não usamos: `gosu` (o contêiner já roda como `postgres`, nunca como root) e os dois utilitários do TimescaleDB;
   - remoção dos scripts de inicialização da imagem original (ver [0003](0003-postgres-servidor-unico.md)).

   Resultado medido: **0 HIGH/CRITICAL**. O PostgreSQL continua 18.1 e o TimescaleDB continua 2.24.0.
2. **Política no CI:**
   - repositório (dependências, segredos e configuração): falha em qualquer HIGH/CRITICAL;
   - imagens construídas: falha em HIGH/CRITICAL **que já tenha correção** (`--ignore-unfixed`). As vulnerabilidades sem correção publicada ficam registradas aqui e são revistas quando sair versão nova.
3. **Sem root:** todos os contêineres rodam com usuário próprio, `cap_drop: ALL`, `no-new-privileges` e sistema de arquivos somente leitura, com tmpfs só onde o processo precisa escrever.

## Consequências

- O `apk upgrade` deixa a imagem menos reproduzível: dois builds em datas diferentes podem trazer pacotes diferentes. Aceito em troca de corrigir vulnerabilidades conhecidas.
- Vulnerabilidades conhecidas e ainda sem correção (Keycloak 26.8.4): CVE-2026-91403 (java-21-openjdk-headless) e CVE-2026-149235 (nss, nspr e afins), medidas em 2026-12-23.

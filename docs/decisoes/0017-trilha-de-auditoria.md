# 0017. Trilha de auditoria encadeada

**Data:** 2026-12-23 (Etapa 5). **Situação:** aceita.

## Contexto

Cada decisão (liberar ou reprovar um lote, expedir, reatender, comandar o simulador) precisa deixar um registro de quem, o quê, quando, de onde e com qual conteúdo. Alterar um registro antigo tem de ser **detectável**, com o ponto exato da quebra. A detecção precisa funcionar sem depender do serviço que gravou: outra implementação tem de chegar ao mesmo hash.

## Decisão

1. **Um consumidor de todos os tópicos.** O serviço `audit` (Go) lê `telemetry.events.v1`, `inventory.events.v1`, `orders.events.v1`, `audit.actions.v1` e `dlq.v1`, em grupo próprio, desde o início de cada tópico. O offset só é confirmado depois que o lote está gravado. Uma reentrega é descartada pelo `event_id`. Assim, nada se perde e nada se duplica.
2. **Cada registro aponta para o anterior.** O hash é `SHA-256(hash anterior ‖ JSON canônico do registro)`, em hexadecimal. O primeiro registro parte de 64 zeros. O registro canônico tem:
   - `seq`, `eventId`;
   - origem no Kafka: `topic`, `partition`, `offset`;
   - `type`, `source`, `subject`, `correlationId`;
   - ator: `kind`, `id` e `name`;
   - `action`, `outcome`;
   - horário do evento e horário da gravação, em milissegundos UTC;
   - o evento inteiro.
3. **JSON canônico pela RFC 8785 (JCS).** Chaves ordenadas por unidade UTF-16, números no formato do ECMAScript, sem espaços e com escape mínimo. Chave duplicada é recusada. O conteúdo do evento é guardado já canônico, então o hash pode ser recalculado a partir das colunas. O teste de aceite recalcula em Python 300 registros, sem usar o código Go, e chega aos mesmos hashes.
4. **Banco só de inserção.**
   - O papel `audit_app` tem apenas `INSERT` e `SELECT`.
   - Um gatilho recusa `UPDATE`, `DELETE` e `TRUNCATE` até para o dono da tabela.
   - A gravação é serializada por advisory lock, para a cadeia ter uma ordem só, mesmo com mais de uma réplica.
5. **`GET /verify` percorre a cadeia em páginas de 500** e devolve o primeiro registro quebrado, com o tipo do problema:

   | Tipo | Significado |
   | --- | --- |
   | `MISSING` | Falta um número de sequência: um registro foi apagado |
   | `ALTERED` | O registro não confere mais com o próprio hash |
   | `HASH_REWRITTEN` | O registro foi alterado e o hash recalculado; o seguinte ainda aponta para o hash original |
   | `BROKEN_LINK` | O registro não aponta para o hash do anterior |

   Só uma verificação roda por vez; um segundo pedido simultâneo recebe 429.
6. **Mensagem inválida também é registrada.** Ela é gravada como `torre.audit.invalid.message.v1`, com o texto bruto (até 4 KB) e um id determinístico derivado de tópico, partição e offset. Ninguém apaga rastro mandando lixo.
7. **Quem vê o quê.**
   - A linha do tempo de uma excursão (`/timeline/{id}`) é aberta aos três perfis.
   - A busca, o detalhe e a verificação são só para `quality` e `manager`.
   - Os eventos `torre.audit.*` ao vivo, no painel, chegam só a esses dois perfis.
8. **Âncora fora do banco.** A cada minuto (`ANCHOR_INTERVAL`), o serviço escreve no próprio log o número e o hash do último registro.

## Limite

A cadeia torna a adulteração **detectável, não impossível**. Quem controla o banco inteiro pode desligar o gatilho e recalcular a cadeia toda a partir do ponto alterado. Essa reescrita completa só é descoberta comparando a cadeia com uma âncora guardada fora do alcance de quem administra o banco. Na demonstração, a âncora vai para o log do contêiner. Fora dela, iria para um armazenamento de outra administração.

## Consequências

- O aceite 10 cobre os três tipos de adulteração possíveis (alteração, alteração com hash recalculado e exclusão). Os testes adulteram como superusuário, com o gatilho desligado, e desfazem tudo no fim.
- O BFF publica em `audit.actions.v1` toda ação humana, permitida, negada ou com falha. Assim, uma tentativa negada também fica na trilha.
- Memória: 48 MiB de limite, com `GOMEMLIMIT=36MiB` e leitura do Kafka limitada a 1 MiB por busca ([0002](0002-orcamento-de-memoria.md)).

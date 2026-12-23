# 0011. Regras da telemetria: excursão, sem sinal e divergência

- Data: 2026-12-23 (Etapa 2)
- Situação: aceita

## Contexto

A telemetria decide quando uma zona está fora da faixa e quando isso vira excursão. A decisão dispara a quarentena. Por isso, um erro para o lado otimista é pior que um alarme a mais. As leituras chegam duplicadas, atrasadas, fora de ordem ou deixam de chegar.

## Decisão

1. **Relógio do sensor para a regra, relógio de chegada para o sinal.**
   - Abertura e encerramento usam o horário da leitura (`sensor_time`). Por isso, leitura atrasada ou fora de ordem entra no lugar certo da sequência.
   - O `NO_SIGNAL` usa o horário de chegada (`received_at`) comparado com o relógio do serviço. Sensor que para de publicar fica sem sinal, mesmo que o relógio dele esteja errado.
2. **Regra conservadora por zona.**
   - A cada leitura, a zona está fora da faixa se **qualquer** sensor com valor recente estiver fora. Valor recente é o que tem menos de `noSignalAfterSeconds`.
   - A zona só volta à faixa quando **todos** os valores recentes estão dentro.
3. **Abertura e encerramento.**
   - A excursão abre quando a sequência ininterrupta fora da faixa dura pelo menos `maxOutOfRangeSeconds` do perfil da zona. Leitura isolada ou pico curto não abre.
   - A excursão encerra só depois do mesmo tempo de volta dentro da faixa.
   - Há no máximo uma excursão aberta por zona, garantido por índice único parcial no banco.
4. **O encerramento não libera lote.** O evento `ExcursionClosed` registra:
   - `backInRangeSince`;
   - o pico;
   - `durationSeconds = backInRangeSince − firstOutOfRangeAt`.

   Liberar ou rejeitar é decisão da qualidade, no estoque.
5. **Situação da zona.** A precedência é `EXCURSION` > `OUT_OF_RANGE` > `NO_SIGNAL` > `NORMAL`. Falta de dado nunca vira `NORMAL`. Sensor sem sinal tem temperatura desconhecida (`null`), nunca o último valor.
6. **Divergência com histerese.**
   - Compara os sensores da zona que têm sinal, no mínimo dois.
   - Fica ativa quando a diferença passa do limite da zona e só limpa quando volta a 80% do limite ou menos. Assim o alerta não fica piscando.
7. **Calibração vencida.** O sensor com calibração vencida continua sendo lido e é marcado nos eventos e na situação da zona. O dado não some, mas aparece com ressalva.
8. **`correlationid`.**
   - Nasce na abertura da excursão e é igual ao `excursionId`.
   - Enquanto a excursão está aberta, todo evento da zona o carrega.
   - Fora de excursão, cada evento recebe um identificador novo.
9. **Avaliação.**
   - Cada zona é avaliada uma vez por segundo, numa transação com trava consultiva da zona. Com duas réplicas, só uma decide.
   - Os eventos vão para o outbox na mesma transação.
   - A situação da zona (`ZoneSnapshot`) é publicada quando muda e, sem mudança, a cada 5 s.

## Consequências

- Um sensor quebrado que lê alto abre excursão. Isso é intencional: no pior caso, a qualidade libera o lote com justificativa.
- O perfil `demo` (30 s fora da faixa, 20 s sem sinal) existe só para a demonstração caber em minutos. O `padrao` usa 5 min e 2 min. Nenhum dos dois é limite regulatório.
- As regras têm testes unitários (`services/go/internal/telemetry/evaluate_test.go`) e de aceite (`tests/acceptance/test_telemetry.py`).

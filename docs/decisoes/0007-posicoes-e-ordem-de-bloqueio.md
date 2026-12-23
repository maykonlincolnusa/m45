# 0007. Coordenadas da posição e ordem fixa de bloqueio

- Data: 2026-12-23 (Etapa 1)
- Situação: aceita

## Contexto

O prompt de química ([referência](../referencias/prompt-quimica.md)) vai precisar saber o que é "posição vizinha" e "posição acima". Também vai exigir que o estoque bloqueie várias linhas na mesma transação sem travar em impasse. As duas coisas são neutras de segmento e custam pouco na Fase 1. Já retroceder depois exigiria migrar o endereçamento.

## Decisão

1. **Endereço da posição com coordenadas.** Cada posição tem `zone`, `aisle` (rua), `bay` (módulo) e `level` (nível, de 1 no chão para cima). O código legível segue o formato `CF-01-A-03-2`: zona, rua, módulo e nível. A combinação é única por zona.
2. **Ordem fixa de bloqueio.** Toda transação que bloqueia mais de uma linha de saldo faz isso numa ordem total e estável, por `(zone, aisle, bay, level, lot_id)`, com `SELECT ... FOR UPDATE` e `lock_timeout` curto. Isso vale para a quarentena por zona e para a baixa por gRPC. A ordem única evita impasse quando quarentena e saída disputam as mesmas linhas.
3. Na Fase 1 **não existe** cálculo de vizinhança, classe de perigo ou motor de regras. Só os dados e a ordem de bloqueio.

## Consequências

- O seed já traz posições com rua, módulo e nível.
- O teste de concorrência da Fase 1 (aceite 5) exercita a ordem de bloqueio.

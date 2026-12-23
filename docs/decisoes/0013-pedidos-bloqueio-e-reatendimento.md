# 0013. Pedidos: bloqueio, desbloqueio e reatendimento

**Data:** 2026-12-23. **Situação:** aceita.

## Contexto

Uma quarentena bloqueia todo pedido não expedido que usa o saldo afetado. A saída precisa conferir e baixar o saldo no estoque na mesma transação. Quando quarentena e saída acontecem juntas, só uma pode vencer. Faltava definir:

- o que acontece com o pedido quando a qualidade decide o lote;
- como o operador reatende o pedido com outro lote.

## Decisão

1. **O pedido guarda o que reservou.** O serviço `orders` guarda o lote, a posição e a quantidade que o estoque devolveu na reserva. A quarentena chega pelo evento `QuarantineApplied` e bloqueia os pedidos `RESERVED`, `PICKING` ou `READY` com alocação no mesmo lote e posição. Quem tem o mesmo lote em outra zona não é bloqueado. O pedido lembra o estado anterior ao bloqueio.
2. **Liberação devolve o pedido.** Quando todas as quarentenas que bloquearam o pedido foram liberadas (`RELEASED`), ele volta sozinho ao estado anterior. O fim da excursão não desbloqueia nada: só a decisão humana.
3. **Reprovação não devolve.** Um lote reprovado (`REJECTED`) mantém o pedido bloqueado até o operador reatender ou cancelar.
4. **Reatendimento é ação do operador.** O pedido libera a reserva antiga e pede ao estoque outra reserva por FEFO, excluindo os lotes que o bloquearam. Se o bloqueio veio de uma saída recusada, ainda sem o lote conhecido, todos os lotes da reserva antiga ficam de fora. Sem saldo alternativo, o pedido continua bloqueado, agora por `INSUFFICIENT_STOCK`. O evento `OrderReallocated` registra a alocação anterior e a nova.
5. **A saída é decidida no estoque.** A ação "expedir" trava a linha do pedido e chama `ConfirmShipment` por gRPC. O estoque trava os saldos na ordem fixa ([0007](0007-posicoes-e-ordem-de-bloqueio.md)) e só então relê as quarentenas.
   - Se a quarentena chegou antes, nada é baixado e o pedido fica `BLOCKED`.
   - Se a saída chegou antes, a quarentena encontra o lote já expedido e registra `SHIPPED_DURING_EXCURSION`.
6. **Chave de idempotência por versão do pedido.** Toda chamada gRPC leva `ação:pedido:vN`, em que N é a versão do pedido. Se o banco de pedidos falhar depois da resposta do estoque, a nova tentativa recebe a mesma resposta e não baixa duas vezes.
7. **Reserva automática.** Pedidos criados (seed ou API) são reservados na hora. Se o estoque estiver fora do ar, um laço em segundo plano tenta de novo a cada 3 s.

## Consequências

- A transação do pedido fica aberta durante a chamada gRPC, com prazo de 10 s. Nesse intervalo, o consumidor que bloqueia pedidos espera a trava da linha. Não há espera circular: o estoque nunca espera o banco de pedidos.
- O aceite 5 dispara a saída e, de 0 a 63 ms depois, uma excursão na mesma zona, 100 vezes. O teste exige três coisas:
  - os dois desfechos aparecem;
  - toda saída vencedora fica marcada `SHIPPED_DURING_EXCURSION`;
  - nenhum saldo fica negativo ou com reserva acima do saldo.
- Escrever esse teste revelou um defeito do estoque. O gatilho do livro de movimentações usava `INSERT ... ON CONFLICT`, e o PostgreSQL confere o `CHECK` da linha proposta antes de resolver o conflito. Com isso, toda saída era recusada. A migração `20261223150000` faz a saída só atualizar o saldo existente.

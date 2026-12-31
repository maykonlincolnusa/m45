# 0022. Sem API de temperatura: nada consulta a internet em execução

- Data: 2026-12-31
- Situação: aceita. Substitui os itens 1 e 3 da [0009](0009-dados-publicos-reais.md); o item 2 (municípios do IBGE) continua valendo

## Contexto

O simulador lia a temperatura externa num serviço público de meteorologia. O valor quase não mudava a cena: na câmara fria simulada, 10 °C a mais do lado de fora somavam 0,3 °C por dentro. Para isso, a TORRE mantinha a única saída para a internet de toda a pilha, uma rede só para ela e um dado externo não confiável para validar.

O dado também não diz nada a quem cuida de galpão, porto, transportadora ou distribuidora. Nesses lugares, o número que pesa é o tempo do caminhão parado e o que ele custa.

## Decisão

1. **Sai a API de temperatura** e a rede `egress`. O ambiente em volta do galpão simulado passa a ter 27 °C fixos (`OUTSIDE_C`), o mesmo valor que já servia de reserva. As falhas do roteiro não mudam.
2. **Nenhum serviço da TORRE consulta a internet em execução.** Dado público real entra como arquivo versionado, com fonte, data e revisão antes do commit.
3. **Os dados reais passam a ser os da logística**, a começar pela regra de tempo de espera de carga e descarga (Lei 11.442/2007, art. 11).

## Consequências

- A pilha inteira funciona sem internet, e um serviço comprometido não tem para onde enviar dados.
- O treino do modelo de alerta antecipado não muda: ele já usava 27 °C na cena da demonstração e sorteava a temperatura externa nos demais casos.
- O modelo de ameaças troca o item "dado externo" por "saída para a internet".

# 0023. Pátio e docas: relógio de espera, custo estimado e sugestão de doca

- Data: 2026-12-31 (Etapa 9)
- Situação: aceita

## Contexto

O caminhão parado é um custo que portos, galpões, transportadoras e distribuidoras têm em comum, e ele tem regra em lei. A [Lei 11.442/2007, art. 11, §§ 5 a 9](https://www2.camara.leg.br/legin/fed/lei/2007/lei-11442-5-janeiro-2007-549026-normaatualizada-pl.pdf) diz:

- o prazo para carregar ou descarregar é de 5 horas, contadas da chegada ao endereço de destino;
- depois disso, é devido um valor por tonelada e por hora ou fração, sobre a **capacidade total** do veículo, corrigido uma vez por ano pelo INPC;
- o embarcador e o destinatário são obrigados a informar ao transportador a hora de chegada do caminhão, sob pena de multa de até 5% do valor da carga (§ 9).

A ANTT publica o valor em vigor: **R$ 2,50** desde 14/04/2026 ([Nota Técnica SEI 4102/2026](https://www.gov.br/antt/pt-br/assuntos/cargas/carga-descarga/sei_41736493_nota_tecnica___antt_4102.pdf)) e R$ 2,41 no ano anterior.

O dado que falta na operação é simples: a que horas o caminhão chegou, quem deve ir para a doca agora e quanto custa esperar mais uma hora.

## Decisão

1. **Um serviço novo, `yard` (Go), dono do pátio.** Ele guarda a permanência de cada caminhão (chegada, chamada, doca, liberação e saída), o relógio de espera, os alertas, as sugestões e a situação das docas. Tem banco, credenciais e eventos próprios, como os outros serviços.
2. **O relógio é o da lei.** Começa na chegada registrada pelo leitor da portaria e para na liberação do caminhão. Cada permanência guarda a regra em vigor no dia da chegada. Na liberação, o custo fica gravado e não é mais recalculado. Um valor novo entra como uma linha nova, com data.
3. **As duas leituras da lei aparecem sempre, lado a lado.** A nota da ANTT fala nas horas que excedem o limite. O § 8 manda calcular a partir da chegada. Para uma carreta de 30 t que ficou 9 horas, dá R$ 300,00 na primeira leitura e R$ 675,00 na segunda. O sistema mostra as duas, chama de estimativa e não escolhe uma em silêncio. Dinheiro é calculado em centavos inteiros, sem ponto flutuante.
4. **A TORRE sugere e uma pessoa decide.** Para cada doca livre, a ordem é:
   1. quem já esperou o dobro do limite, para um veículo pequeno não esperar para sempre atrás dos grandes;
   2. quem custa mais se esperar mais uma hora;
   3. quem tem menos folga para terminar dentro do limite.

   Carga refrigerada só vai para doca refrigerada, e um caminhão seco só usa essa doca quando nenhum refrigerado precisa dela. Uma sugestão só muda na tela quando deixa de ser possível ou quando outro caminhão custa mais: ela não troca debaixo do dedo de quem vai aprovar. Recusar exige justificativa, e a mesma dupla não volta a ser sugerida por 30 minutos.
5. **O alerta vem antes do prejuízo.** O aviso sai 60 minutos antes do último momento em que o caminhão ainda consegue encostar e terminar no prazo, e não quando o limite estoura.
6. **Uma doca, um caminhão, garantido pelo banco.** A ocupação da doca é um intervalo de tempo, com restrição de exclusão no PostgreSQL. Se duas pessoas mandarem dois caminhões para a mesma doca ao mesmo tempo, só uma consegue. As mudanças do pátio passam por uma trava consultiva única, com espera limitada: são poucas por minuto, e a fila é mais simples de provar do que travas espalhadas.
7. **Pedido bloqueado segura o caminhão.** O pátio lê `orders.events.v1`. Se o pedido está bloqueado, por quarentena por exemplo, o caminhão aparece como carga retida, não recebe sugestão e não pode ser chamado. O relógio continua: a espera existe do mesmo jeito.
8. **Leitores com credencial própria.** A portaria e cada doca têm uma credencial MQTT que só publica no próprio tópico. O que o leitor é e onde está vem do cadastro, nunca da mensagem.
9. **Leitor falha; a operação não para.** Qualquer etapa pode ser registrada à mão, com justificativa e o nome de quem registrou. A chegada à mão começa a contar na hora do registro: um horário passado, digitado, não provaria nada.
10. **Sem placa, motorista ou documento.** O caminhão é um código do local (`CAM-104`), e a transportadora vem do cadastro. A pergunta da tela não precisa de dado pessoal.
11. **Sexto tópico: `yard.events.v1`.** O projeto se limitava a 5 tópicos para caber em qualquer barramento gerenciado. O pátio é um domínio com dono e chave de partição próprios (a permanência). Reaproveitar o tópico de outro serviço quebraria a regra de um dono por tópico. O menor limite conferido é o do Azure Event Hubs, 10 por namespace nas camadas Basic e Standard ([cotas do serviço](https://learn.microsoft.com/en-us/azure/event-hubs/event-hubs-quotas), página de 2026-02-06). O teto do projeto passa a ser 6.
12. **Relógio acelerado só na demonstração.** Com `YARD_PROFILE=demo`, 1 segundo vale 3 minutos, e as 5 horas passam em 100 segundos. A regra, em minutos e em reais, não muda, e a tela avisa. Fora do perfil `demo`, o serviço se recusa a subir com velocidade diferente de 1.
13. **Caminhões simulados obedecem ao painel do pátio.** O serviço publica em MQTT o que cada painel mostra, e os caminhões simulados só andam quando são chamados. O motorista que ninguém chama vai embora depois de 8 minutos reais. Nenhum caminhão chega sem comando.
14. **O modo TV mostra só contadores do pátio**: caminhões no pátio, aguardando, perto do limite, acima do limite e docas livres. Sem código de caminhão, empresa ou valor ([0020](0020-modo-tv.md)).
15. **Bancos novos em instalações existentes.** Os bancos e papéis eram criados só na primeira subida do PostgreSQL. Agora um contêiner que roda e sai, `db-init`, cria o que faltar a cada subida, sem tocar no que já existe ([0003](0003-postgres-servidor-unico.md)).

## O que fica de fora

- Agendamento de janelas, rastreamento na estrada e integração com o DT-e.
- Cobrança: o valor é uma estimativa para decidir melhor, não uma fatura nem um parecer jurídico.
- Mais de um pátio na mesma instalação.

## Consequências

- O comprovante da permanência reúne as etapas, quem registrou cada uma, as duas contas por extenso e os registros da trilha com o SHA-256.
- O compose passou a somar 2688 MiB de limites nesta etapa, dos 3072 MiB do teto ([0002](0002-orcamento-de-memoria.md)).
- A previsão do tempo de doca é uma média por tipo de veículo, do cadastro. Se ela estiver errada, o alerta sai cedo ou tarde demais.
- Um pátio criado do zero não conhece o estado de pedidos com evento mais antigo que a retenção do barramento, de 7 dias. O caminhão desse pedido aparece sem a situação do pedido.

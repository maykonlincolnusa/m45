# 0024. Central de alertas, relatório de falhas e um lugar para cada domínio

- Data: 2026-12-31 (Etapa 9)
- Situação: aceita

## Contexto

Cada domínio já avisava sobre os próprios problemas, cada um na sua tela: a câmara fora da faixa em uma, o caminhão perto do limite em outra, o pedido retido em uma terceira. Quem chega ao posto precisa saber três coisas sem abrir todas: o que resolver primeiro, se alguém já está cuidando e o que a TORRE **não** está conseguindo ver.

Não existe algoritmo que encontre "qualquer falha". Existe a lista do que é conferido, e ela precisa estar na tela junto com o que ficou de fora.

## Decisão

1. **Um serviço que só escuta: `alerts` (Go).** Ele lê os eventos dos outros domínios e mantém uma fila de ocorrências. Não libera lote, não chama caminhão e não muda pedido. Se ele parar, a operação continua.
2. **Ocorrência é uma situação, não uma mensagem.** O mesmo caminhão avisado três vezes é uma ocorrência só, e as cargas que saíram da mesma zona durante uma excursão também. Ela abre, pode piorar, alguém assume e termina.
3. **Três gravidades.** Crítica: há perda agora. Atenção: haverá, se ninguém agir. Aviso: vale saber.
4. **A ordem da fila cabe em uma frase:** primeiro as críticas; entre iguais, o que ninguém assumiu; depois, o que mais perde nas próximas duas horas; depois, o prazo mais próximo; por fim, a mais antiga. Quem olha precisa entender por que algo está no topo, e por isso não há nota calculada por fórmula.
5. **Assumir não é resolver.** "Assumir" quer dizer "eu vi e estou cuidando". A ocorrência termina sozinha quando o domínio informa que a situação acabou. Fechar uma quarentena na fila não libera o lote: a decisão continua sendo da qualidade.
6. **O que ainda existe não some com um clique.** Só a gestão descarta, com justificativa, e a decisão vai para a trilha de auditoria.
7. **Sem dono, sobe.** Uma ocorrência crítica sem ninguém em 10 minutos vai para a gestão, uma única vez. Uma de atenção, em 30 minutos. Na demonstração, 1 e 3 minutos.
8. **"Relacionado", nunca "causado por".** A central liga ocorrências que citam o mesmo lote, pedido, caminhão ou zona. Causa é conclusão de gente.
9. **Etapa lenta aprendida do próprio histórico.** O tempo normal de cada etapa (encostar, operar por tipo de veículo, sair, separar, decidir quarentena) é a mediana das etapas encerradas, e o limite usa o desvio absoluto mediano. Poucos valores absurdos não mudam o padrão, o que aconteceria com média e desvio padrão. Com menos de 8 exemplos a central não opina, e o relatório diz isso.
10. **Silêncio também é procurado.** Um serviço parado não manda evento. A central pergunta a cada 5 segundos se cada um está pronto. Três perguntas sem resposta abrem uma ocorrência crítica.
11. **A trilha se confere sozinha.** O serviço `audit` percorre a cadeia inteira a cada minuto e informa a quebra na própria prontidão, sem sair do ar ([0017](0017-trilha-de-auditoria.md)). A central abre a ocorrência, e só uma pessoa a encerra.
12. **Aviso preso é corrigido pelo estado.** Se o evento de fim de uma excursão se perder, o retrato periódico da zona encerra a ocorrência.
13. **Passado não vira alarme.** Ao ser instalada, a central lê os eventos guardados para saber o que está aberto, sem anunciar nada. Ela só aprende tempos e só conta no relatório o que acompanhou ao vivo.
14. **Sétimo tópico: `alerts.events.v1`.** Cada mudança de ocorrência é um evento com contrato. O teto do projeto continua sendo o da [0023](0023-patio-e-docas.md): 10 tópicos.

### As telas

- **Torre** passa a ser "o que resolver primeiro", com o fluxo do incidente logo acima.
- **Cada um dos seis domínios do fluxo tem a sua tela no menu:** Temperatura, Excursões, Quarentena, Pedidos, Qualidade e Auditoria. A decisão da qualidade sai da Quarentena e vai para a tela Qualidade. A Quarentena mostra o que está retido.
- **Temperatura fala de operação, não só de graus.** Ela mostra as quatro frentes que dependem do frio (armazenagem, separação e expedição, docas e caminhões no pátio) e, em cada câmara, o que está guardado: produtos, donos da mercadoria e pedidos que saem dali. A temperatura dentro do baú do caminhão não é medida, e a tela diz isso.
- **Relatório de falhas:** por domínio, quantas houve, quantas estão abertas, quantas subiram para a gestão, quanto duraram e quando começaram. No fim, o que é conferido e o que não é.
- **TensorBoard:** `scripts/report.sh` leva as mesmas ocorrências para as curvas do TensorBoard, em `127.0.0.1:6006`. O arquivo é gerado na hora, a partir do banco, e não vai para o repositório.

## O que fica de fora

- Mensagem por telefone, e-mail ou aplicativo.
- Medida de desempenho por pessoa. O relatório mede a resposta da operação.
- Causa raiz e previsão de falha.
- Falha que nenhum domínio informa: um sensor que mede errado sem divergir do vizinho, um lote guardado na posição errada, um caminhão que nunca passou pelo leitor.

## Consequências

- O serviço entra com 48 MiB de limite. O compose soma 2736 MiB, dos 3072 MiB do teto ([0002](0002-orcamento-de-memoria.md)).
- A quebra da trilha aparece em até cerca de um minuto, sem ninguém apertar "verificar". O custo dessa conferência cresce com o tamanho da cadeia.
- A central depende dos eventos: um domínio novo só aparece na fila quando ganha a sua regra.

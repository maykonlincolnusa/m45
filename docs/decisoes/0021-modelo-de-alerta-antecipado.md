# 0021. Modelo de alerta antecipado de excursão (Keras e TensorBoard)

- Data: 2026-12-23
- Situação: aceita. É um estudo, fora do caminho que decide quarentena.

## Contexto

A regra da telemetria é simples e auditável. A zona fica fora da faixa quando qualquer sensor sai dela. A excursão abre depois de um tempo configurado assim, 30 s no perfil de demonstração.

A regra não diferencia porta aberta de falha de refrigeração, nem um sensor descalibrado. Ela só age depois do tempo fora da faixa. A pergunta do estudo: uma rede pequena, lendo os dois sensores de uma câmara, reconhece a situação antes da regra e com poucos alarmes falsos?

## Decisão

1. **Dados sintéticos da física do próprio simulador.**
   - O gerador (`ml/excursion_data.py`) usa as mesmas equações de `services/simulator/sim.py`, copiado para a imagem de treino.
   - Cada sequência tem 4 minutos de dois sensores lidos a cada 2 s, num de quatro cenários: normal, porta aberta, falha de refrigeração e sensor descalibrado.
   - Temperatura externa, ponto de ajuste, viés e ruído dos sensores e as constantes físicas variam em torno dos valores do simulador. O modelo não decora uma curva só.
   - O rótulo é a verdade física de cada leitura.
2. **Uma rede pequena, em Keras.**
   - Entrada: as últimas 30 leituras (60 s) com 4 atributos (os dois sensores em escala, a diferença entre eles e a variação).
   - Camadas: duas convoluções causais, uma GRU de 32 e uma saída softmax com as 4 situações.
   - Semente fixa e operações determinísticas: a mesma execução dá o mesmo resultado.
3. **Comparação justa com a regra.**
   - O alarme do modelo exige probabilidade de pelo menos 0,9 em 2 leituras seguidas (4 s).
   - O relatório mede, em sequências de teste que o treino não viu:
     - exatidão por classe e matriz de confusão;
     - atraso de detecção desde o início do evento;
     - antecedência em relação à abertura de excursão pela regra;
     - alarmes falsos em operação normal.
   - O cenário da demonstração (falha de refrigeração com os valores exatos do simulador) vira um gráfico próprio.
4. **TensorBoard para o relatório.**
   - Curvas de perda e exatidão por época, a matriz de confusão como imagem e o texto do relatório ficam nos registros do TensorBoard (`ml/tensorboard`).
   - `scripts/tensorboard.sh` abre esses registros em `127.0.0.1:6006`, com a mesma imagem do relatório de falhas ([0024](0024-central-de-alertas.md)), que não carrega o TensorFlow.
   - O mesmo conteúdo sai em `ml/results/relatorio.md`, com as figuras em PNG. Todo número do relatório é medido pela execução que o gerou, com a máquina e o tempo informados.
5. **Treino nesta máquina, em contêiner, sem rede.**
   - `scripts/train.sh` constrói `torre/ml:local`; os testes do gerador rodam no build.
   - O treino roda com 1536 MiB, sistema de arquivos somente leitura, sem capacidades e com `--network none`.
   - O TensorFlow não cabe ao lado da pilha no orçamento de memória ([decisão 0002](0002-orcamento-de-memoria.md)). Por isso o script recusa rodar com a TORRE no ar: primeiro `scripts/down.sh`, depois `scripts/up.sh`.
6. **Fora do caminho de decisão.** O modelo não abre excursão, não aplica quarentena e não roda nos serviços. Quem decide continua sendo a regra configurada e, sobre cada lote, a qualidade, com justificativa.

## Consequências

- Os dados são sintéticos. O resultado mostra o método e o encanamento (dados, treino, avaliação e relatório) e não prevê desempenho em câmara real. Para isso seriam precisos dados reais rotulados.
- Versões exatas em `ml/requirements.in`, com a trava completa em `ml/requirements.txt`. O Trivy do CI examina esse arquivo junto com o resto do repositório.
- O modelo treinado (`ml/results/model.keras`) e os registros do TensorBoard ficam no repositório. Assim o relatório é conferível sem treinar de novo.

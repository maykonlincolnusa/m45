# Relatório do modelo de alerta antecipado

Gerado por `ml/train.py` em 2026-12-23T20:11:56+00:00. Todos os números abaixo foram medidos nesta execução.

**Dados sintéticos:** gerados pela física do simulador (`services/simulator/sim.py`), com variação das constantes. O modelo não foi validado com câmara real.

## Máquina e tempo

- Python 3.14.11, TensorFlow 2.22.1, Keras 3.16.0, Linux aarch64, 6 CPUs visíveis no contêiner.
- Geração dos dados: 3.0 s; treino: 104.9 s (25 épocas); total: 126.5 s.
- Modelo com 11.044 parâmetros; inferência em lote: 0.0417 ms por janela.

## Conjunto de teste

500 sequências que o modelo nunca viu (semente diferente). 45.500 janelas de 60 s. Acurácia: **99.8%**.

| Situação | Precisão | Sensibilidade | F1 | Janelas |
| --- | --- | --- | --- | --- |
| Normal | 99.9% | 99.8% | 0.998 | 28617 |
| Porta aberta | 97.3% | 99.1% | 0.982 | 1524 |
| Falha de refrigeração | 99.8% | 99.6% | 0.997 | 7508 |
| Sensor descalibrado | 100.0% | 100.0% | 1.000 | 7851 |

## Alerta de falha de refrigeração

Alerta: probabilidade >= 0.9 em 2 leituras seguidas. A regra de referência é a da telemetria: qualquer sensor fora de 2 a 8 °C por 30 s seguidos.

- Falhas reconhecidas: 125/125.
- Tempo do início da falha ao alerta: mediana 2 s, p90 4 s.
- Antecedência sobre a abertura da excursão pela regra: mediana 36 s, p90 44 s; alerta antes da regra em 125/125 falhas.
- Alarme falso de falha: 0/125 sequências de porta aberta, 0/125 normais e 0/125 com sensor descalibrado.
- Sensor descalibrado reconhecido em mediana 2 s depois do início.

## Cena da demonstração

Com exatamente as constantes do simulador (as da cena do painel):

- falha de refrigeração começa em 100 s; alerta do modelo em 104 s; a regra abre a excursão em 140 s;
- porta aberta por 10 s: sem alerta de falha; a regra não abre excursão.

![Cena da demonstração](cena-da-demonstracao.png)

![Matriz de confusão](matriz-de-confusao.png)

![Curvas de treino](curvas-de-treino.png)

# 0009. Dados públicos reais: temperatura externa e cidades

- Data: 2026-12-23 (Etapa 2)
- Situação: o item 2 vale; os itens 1 e 3 foram substituídos pela [0022](0022-sem-api-de-temperatura.md)

## Contexto

O objetivo é trocar números inventados por números reais vindos de API pública, onde isso não fere a regra do projeto: nenhum nome de empresa, marca ou pessoa real, e nada que sugira cliente ou uso em produção. Também não dá para usar a leitura dos sensores internos como dado real, porque a cena precisa que a câmara esquente quando o roteiro mandar.

## Decisão

1. **Temperatura externa real.** O simulador lê o METAR (boletim meteorológico de aeroporto) do serviço público `aviationweather.gov`, do governo dos EUA, de domínio público:
   - estações SBRJ (Santos Dumont) e SBGL (Galeão), em `https://aviationweather.gov/api/data/metar?ids=SBRJ,SBGL&format=json`;
   - consulta no máximo a cada 10 minutos, com tempo limite curto e `User-Agent` genérico, sem nenhum dado de quem usa o sistema;
   - sem resposta, usa o último valor válido; sem nenhum valor, usa 27 °C marcado como **reserva**;
   - a temperatura externa só influencia a física simulada (a câmara troca calor com o ambiente). A leitura dos sensores continua simulada, e a tela diz isso.
2. **Cidades reais.** Os destinos dos pedidos são municípios reais do RJ com o código oficial do IBGE (`servicodados.ibge.gov.br`, consultado em 2026-12-23). A lista fica gravada no gerador do seed, para o seed ser determinístico e funcionar sem internet. Pedido, cliente e depositante continuam fictícios.
3. **Rede.** Só o simulador ganha saída para a internet, por uma rede própria (`egress`). Os outros serviços continuam na rede `backend`, que é interna.
4. **Descartado.** A API de clima da BrasilAPI (CPTEC) respondia campos `undefined` no teste de 2026-12-23. Também ficam fora CNPJ, endereço de empresa, marca e qualquer dado de pessoa.

## Consequências

- O `/status` do simulador mostra a fonte (`METAR SBRJ`, `METAR SBGL` ou `reserva`), o horário da observação e o valor. O painel exibe a mesma informação.
- Os testes de aceite não dependem da internet: com ou sem METAR, a câmara simulada se comporta igual dentro da faixa, e as falhas do roteiro dominam a física.
- O modelo de ameaças ganha um item: a resposta da API externa é dado não confiável, validado por faixa (-10 °C a 50 °C) antes do uso.

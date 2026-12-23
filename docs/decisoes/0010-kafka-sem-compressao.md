# 0010. Mensagens Kafka sem compressão

- Data: 2026-12-23 (Etapa 2)
- Situação: aceita

## Contexto

O cliente Kafka do Go (franz-go) comprime com snappy por padrão. O teste de aceite em Python não conseguiu ler as mensagens, e o problema é maior que o teste. Na documentação da Microsoft consultada em 2026-12-23, a compressão Kafka no Event Hubs só existe nas camadas Premium e Dedicated, e só com gzip. A camada Standard, prevista para as fases seguintes, não aceita lote comprimido.

Fontes: [suporte ao protocolo Kafka no Event Hubs](https://learn.microsoft.com/en-us/azure/event-hubs/azure-event-hubs-apache-kafka-overview) e [configurações recomendadas para clientes Kafka](https://learn.microsoft.com/azure/event-hubs/apache-kafka-configurations).

## Decisão

Todo produtor da TORRE envia sem compressão: `kgo.NoCompression()` no Go e `CompressionType.None` (o padrão) no .NET. Isso entra na lista de restrições de Azure, ao lado de "sem compaction e sem transações Kafka".

## Consequências

- As mensagens são pequenas (eventos JSON de 0,5 KB a 3 KB), então o custo de rede é baixo.
- Qualquer consumidor, em qualquer linguagem, lê os tópicos sem biblioteca de compressão.

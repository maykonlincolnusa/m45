# 0016. Processamento de dados e robustez sob volume

**Data:** 2026-12-23. **Situação:** aceita. A parte de medição fica para a Etapa 7.

## Contexto

Uma instalação real recebe leituras contínuas de muitos sensores e eventos de várias frentes ao mesmo tempo: estoque, pedidos, docas e qualidade. A plataforma não pode travar nem perder dado quando um serviço cai ou o volume sobe. A referência é a engenharia de sistemas intensivos em dados descrita por Martin Kleppmann em *Designing Data-Intensive Applications*.

## O que já está aplicado

| Princípio | Como está na TORRE | Prova automatizada |
| --- | --- | --- |
| Log de eventos como espinha dorsal | Serviços se integram por 6 tópicos Kafka, não por chamadas encadeadas | Contratos validados em toda publicação e consumo |
| Ordem por chave, paralelismo entre chaves | Chave = zona, pedido ou permanência no pátio. A mesma chave é processada uma vez por vez, chaves diferentes em paralelo (o mesmo efeito do modelo de atores) | Aceite 4 (mesma mensagem 3 vezes) |
| Sem escrita dupla | Outbox: o dado e o evento são gravados na mesma transação | Reinício da telemetria e do estoque sem perda |
| Efeito único com reentrega | Consumidor grava o id do evento na mesma transação do efeito | Aceite 4 |
| Falha isolada | Mensagem inválida vai para a DLQ, sem travar o consumo; falha temporária repete sem limite | Teste de DLQ |
| Concorrência sem travamento | Travas de linha em ordem fixa ([0007](0007-posicoes-e-ordem-de-bloqueio.md)), idempotência no gRPC por versão | Aceite 5 (100 corridas) |
| Dado derivado de fatos imutáveis | Saldo vem do livro de movimentações, que só aceita inserção | Testes de infraestrutura |

## O que falta, em ordem

1. **Escala horizontal medida.** Hoje cada serviço roda uma réplica com um consumidor. Na Etapa 7, os tópicos ganham mais partições e cada serviço roda com 2 réplicas no mesmo grupo de consumo. Os testes de aceite e de corrida são repetidos assim. O advisory lock da outbox já garante um publicador por vez.
2. **Contrapressão.** A ingestão MQTT passa a ter fila limitada e a medir descartes; o BFF ganha limite de requisições por usuário (Etapa 5).
3. **Isolamento entre dependências.** Prazo em toda chamada (já existe no gRPC e no banco), disjuntor na chamada ao estoque e limite de conexões por dependência.
4. **Teste de carga.** Medir vazão de leituras e latência de ponta a ponta (da leitura fora da faixa até o pedido bloqueado), com comando e máquina informados. Nenhum número entra no README antes disso.
5. **Escala automática no Kubernetes** pelo atraso do grupo de consumo (Etapa 8, [0014](0014-nuvem-portavel-kubernetes-e-terraform.md)).

## Consequências

- O núcleo não troca de arquitetura para crescer: escala por partição e réplica, mantendo a ordem por chave.
- O limite real só é conhecido depois da medição da Etapa 7. Até lá, a documentação não afirma capacidade.

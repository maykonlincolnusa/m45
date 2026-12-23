# 0004. Escopo: uma instalação por empresa, depositante no modelo e núcleo neutro

- Data: 2026-12-23 (Etapa 0)
- Situação: aceita, decidida pelo usuário

## Contexto

Depois do prompt original, o usuário acrescentou que a TORRE deve servir tanto para grandes marketplaces e operadores logísticos quanto para empresas menores, e para outros segmentos além de farma: alimentício, químico e elétrico. Ele também esclareceu que **não vai vender como SaaS**: cada empresa recebe o próprio projeto.

## Decisão

1. **Uma instalação por empresa.** Cada cliente tem seu próprio ambiente: banco, barramento, provedor de identidade e configuração. Não há multi-inquilino nem isolamento entre empresas dentro do mesmo sistema. A base de código é uma só; o que muda de uma empresa para outra é configuração, não uma cópia do código.
2. **Depositante (dono do estoque) no modelo desde a Fase 1.** Um galpão pode guardar mercadoria de vários donos, como sellers de um marketplace ou clientes de um operador logístico. Assim:
   - lote, saldo, pedido e eventos levam o identificador do depositante;
   - um pedido só consome saldo do próprio depositante, sempre por FEFO;
   - a quarentena atinge **todo** o saldo da zona afetada, de qualquer depositante;
   - o seed terá 3 depositantes fictícios de portes diferentes, e o painel filtra por depositante;
   - para uma empresa que só guarda o próprio estoque, existe um único depositante.
3. **Núcleo neutro, cena farma.** A Fase 1 continua sendo a cena da câmara fria farma, mas as regras que mudam por segmento ficam em dados configuráveis:
   - **condição de armazenagem** exigida pelo produto e oferecida pela zona (na Fase 1, só "refrigerado 2–8 °C" e "ambiente"). A regra "refrigerado não vai para zona seca" vira uma checagem de compatibilidade entre as duas;
   - **perfil de telemetria da zona**: faixa, tempo fora da faixa, limite de divergência, perfil `padrao` e `demo`;
   - **motivo do bloqueio** no saldo (na Fase 1, só `TEMPERATURE_EXCURSION`), com referência à excursão e ao `correlationid`.
4. **Roteiro de fases atualizado.** Só a Fase 1 é construída agora. Nenhuma pasta ou stub das outras é criada.

   | Fase | Segmento |
   | --- | --- |
   | 1 | Farma: núcleo do galpão + cadeia fria (agora) |
   | 2 | Alimentício: reaproveita a cadeia fria |
   | 3 | Químico |
   | 4 | E-commerce: marketplaces e varejo online |
   | 5 | Energia, elétrico e indústria |

5. **Nenhum nome real no repositório.** Empresas citadas como público-alvo não aparecem em código, seed, telas ou documentação. Os textos falam em "marketplaces, operadores logísticos e empresas de menor porte". Depositantes, produtos e o galpão do seed são inventados e marcados como fictícios.

## Consequências

- Custo pequeno na Fase 1: uma coluna e uma regra a mais em estoque e pedidos, e um campo a mais nos eventos.
- Evita uma migração de dados e de contratos de eventos quando entrarem marketplaces e operadores logísticos.
- Na Etapa 8, a estimativa da Azure será **por empresa** (um ambiente por cliente).
- O segmento alimentício passa a ser a Fase 2, e o total de fases do roteiro sobe de 4 para 5.

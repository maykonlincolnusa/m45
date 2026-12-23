# 0004. Escopo: uma instalação por empresa, depositante no modelo e núcleo neutro

- Data: 2026-12-23 (Etapa 0)
- Situação: aceita

## Contexto

A TORRE deve servir tanto a grandes marketplaces e operadores logísticos quanto a empresas menores, e a outros segmentos além de farma: alimentício, químico e elétrico. O modelo de entrega **não é SaaS**: cada empresa recebe a própria instalação.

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
   | 1 | Farma: núcleo do galpão + cadeia fria |
   | 2 | Produtos químicos |
   | 3 | E-commerce, frota e planejamento |
   | 4 | Energia, indústria e segurança de automação, a última |

   Revisão de 2026-12-23: a ordem inicial (2 alimentício, 3 químico, 4 e-commerce, 5 energia) foi substituída pela ordem acima. O alimentício não tem fase própria: usa o núcleo neutro e a cadeia fria da Fase 1 (perfis de zona por configuração).

5. **Uma plataforma para várias frentes operacionais, nunca um sistema por segmento** (revisão de 2026-12-23). Galpão e armazenagem, farma, alimentos, químicos, e-commerce e entrega, energia e automação industrial são frentes da mesma plataforma.
   - Os serviços são divididos por capacidade: telemetria, estoque, pedidos, auditoria e painel.
   - O nome de uma fase indica a cena que a demonstra, não um produto separado.
   - Os serviços novos das fases seguintes seguem a mesma regra e ficam disponíveis para qualquer frente: motor de regras, leitura de ficha de segurança, alertas, canais de venda, previsão de demanda, gateway de borda e detecção em automação.
6. **Nenhum nome real no repositório.** Empresas citadas como público-alvo não aparecem em código, seed, telas ou documentação. Os textos falam em "marketplaces, operadores logísticos e empresas de menor porte". Depositantes, produtos e o galpão do seed são inventados e marcados como fictícios.

## Consequências

- Custo pequeno na Fase 1: uma coluna e uma regra a mais em estoque e pedidos, e um campo a mais nos eventos.
- Evita uma migração de dados e de contratos de eventos quando entrarem marketplaces e operadores logísticos.
- Na Etapa 8, a estimativa da Azure será **por empresa** (um ambiente por cliente).
- O segmento alimentício é atendido pelo núcleo neutro, sem fase própria, conforme a revisão do roteiro acima.

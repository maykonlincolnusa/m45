# 0020. Modo TV: painel de parede, só leitura, sem login

- Data: 2026-12-23 (Etapa 6)
- Situação: aceita.

## Contexto

Numa operação, a tela de acompanhamento costuma ficar numa TV na parede do galpão ou da sala de controle, onde ninguém faz login. O painel exige login e perfil em todas as telas, e as APIs internas só respondem a um token com perfil.

Uma tela sem login não pode virar porta para o resto. Ela não pode:
- executar ação;
- mostrar dado de pessoa, lote ou pedido;
- mudar o que devolve conforme parâmetros.

## Decisão

1. **A tela `/tv` no painel e a rota `GET /tv/snapshot` no BFF.** A rota fica fora de `/api/`, e a regra "toda rota `/api/` exige sessão" continua sem exceção.
2. **Só o que uma TV precisa mostrar.**
   - Por zona: código, nome, status, temperatura média dos sensores com sinal, faixa, início e pico da excursão aberta, quantos sensores têm sinal e quantos estão sem sinal, e quantos lotes estão em quarentena.
   - Quatro totais: excursões abertas, lotes em quarentena, pedidos bloqueados e sensores sem sinal.
   - Do pátio (Etapa 9, [0023](0023-patio-e-docas.md)), só contadores: caminhões no pátio, aguardando doca, perto do limite de espera, acima do limite, docas livres e total de docas. Se o serviço do pátio não responder, a tela avisa e as câmaras continuam.
   - Cada campo é montado de novo no BFF. Nada do que os serviços respondem passa direto.
   - Ficam de fora: identificadores, nomes de pessoas, números de lote e de pedido, posições, depositantes, sensores, códigos de caminhão e de doca, transportadoras, valores em reais e a trilha de auditoria.
3. **Sem parâmetro, sem cookie e sem cache no navegador.**
   - Qualquer parâmetro na URL recebe 400.
   - A resposta não cria cookie e vem com `Cache-Control: no-store`.
   - O CORS vale só para o painel.
4. **Uma leitura dos serviços a cada 3 s**, compartilhada por todas as telas abertas, e no máximo 120 requisições por minuto por endereço. A tela pede o resumo a cada 5 s e avisa quando o dado fica mais de 20 s sem atualização.
5. **Conta de serviço com perfil próprio.**
   - O BFF lê os serviços com a conta de serviço do cliente `torre-bff` (credenciais de cliente). A conta tem um único perfil, `viewer`.
   - Os serviços aceitam `viewer` em cinco leituras: `GET /zones` (telemetria), `GET /holds` (estoque), `GET /orders` (pedidos), `GET /yard` (pátio) e `GET /board` (central de alertas, da qual a tela só usa os contadores). Todo o resto responde 403, inclusive a trilha de auditoria.
   - O gRPC do estoque continua aceitando só o serviço de pedidos.
   - O BFF se recusa a usar a conta se ela vier com perfil do painel (`operator`, `quality` ou `manager`).
   - Um token com `viewer` não abre sessão no painel, que só aceita os três perfis.
6. **As leituras dos serviços passam a exigir perfil.** Antes, estoque, pedidos e telemetria aceitavam leitura de qualquer token emitido para o painel. Agora exigem um dos três perfis, ou `viewer` nas cinco leituras acima. Um usuário sem perfil, que já não entrava no painel, também não lê os serviços.
7. **Desligado por padrão (`TV_MODE=false`).** O compose local liga, porque é a demonstração. Fora dele, precisa ser ligado de propósito.

## Consequências

- Quem alcança a porta do painel vê o estado das câmaras e os contadores sem login. Na demonstração, as portas ficam presas a `127.0.0.1`. Numa rede de verdade, a TV deve ficar numa rede interna ou atrás de um proxy que restrinja a origem.
- O Keycloak só importa o realm na primeira subida, então a mudança do realm vale para instalações novas. Uma instalação existente recebe a mudança com `scripts/reset.sh`.
- Testes:
  - unidade, no BFF: campos, parâmetros, cache, limite e falha de serviço;
  - aceite: o resumo bate com os serviços;
  - segurança: campos conferidos contra os valores reais, parâmetros, métodos, caminhos, cookie, CORS, limite, e o perfil `viewer` em cada rota de cada serviço e no gRPC;
  - navegador: a tela abre sem login, sem controles e sem cookie, e só lê o resumo.

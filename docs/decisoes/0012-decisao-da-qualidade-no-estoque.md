# 0012. Decisão da qualidade validada no próprio estoque

- Data: 2026-12-23 (Etapa 3)
- Situação: aceita

## Contexto

Liberar ou reprovar um lote em quarentena é a decisão mais sensível da cena. O painel e o BFF (Etapa 5) vão checar o perfil do usuário. Se só eles checassem, qualquer coisa capaz de falar com o estoque pela rede interna poderia liberar lote.

## Decisão

1. **O estoque exige o token do próprio usuário** em `POST /holds/{id}/decision`, além do que o BFF já faz:
   - JWT validado contra o Keycloak (OIDC padrão): emissor público, audiência `torre-bff` e assinatura pelas chaves publicadas;
   - perfil `quality` obrigatório;
   - quem decide vem do token (`sub` e `preferred_username`), nunca do corpo da requisição;
   - sem token, a resposta é 401; com outro perfil, 403.
2. **Justificativa obrigatória**, de 10 a 2000 caracteres depois de tirar os espaços. Sem ela, a resposta é 400.
3. **Uma decisão por quarentena:**
   - a atualização só acontece se a quarentena ainda estiver `OPEN`; a segunda decisão recebe 409;
   - um gatilho no banco (`holds_decide_once`) garante o mesmo, mesmo que o código falhe.
4. **O fim da excursão não decide nada.** O estoque só registra `backInRangeSince` e `closedAt`, e a quarentena continua aberta.
5. **Saúde dos serviços .NET:**
   - a imagem *chiseled* não tem shell nem `curl`, então o healthcheck do contêiner usa uma sonda estática em Go (`services/go/cmd/probe`, poucos MiB);
   - a alternativa seria iniciar um segundo processo .NET, mas isso caberia mal no limite de memória.

## Consequências

- O metadado OIDC é lido pela rede interna (`OIDC_METADATA_URL`), enquanto o emissor validado é o público (`OIDC_ISSUER`). Na Azure, os dois apontam para o provedor escolhido.
- Os testes de aceite 7 e 8 cobrem o estoque diretamente. Na Etapa 5, o BFF ganha os mesmos testes.

# 0018. API do painel (BFF): sessão, perfis e eventos ao vivo

**Data:** 2026-12-23 (Etapa 5). **Situação:** aceita.

## Contexto

O painel roda no navegador. Um token OIDC guardado no navegador (em `localStorage`, por exemplo) fica ao alcance de qualquer script injetado na página. Os serviços internos já conferem o token do próprio usuário. Falta uma porta de entrada que:

- faça o login sem expor tokens;
- confira o perfil antes de chamar um serviço;
- registre toda ação humana na trilha;
- entregue os eventos ao vivo.

## Decisão

1. **Padrão BFF.** O `bff` (TypeScript, Fastify) é um cliente OIDC confidencial, com *authorization code* + PKCE S256, `state` e `nonce`. O navegador só vê a página de login do provedor e o cookie desta API: os tokens ficam do lado do servidor.
2. **Sessão num cookie cifrado, sem armazenamento no servidor:**
   - cifra AES-256-GCM, com chave derivada por HKDF de `BFF_SESSION_SECRET` e uma chave por finalidade: o cookie de login nunca vale como cookie de sessão;
   - qualquer réplica atende qualquer requisição, sem contêiner extra no orçamento de memória;
   - o cookie é `HttpOnly`, `SameSite=Strict` e `Path=/`. Com TLS, que é o padrão (`COOKIE_SECURE=true`), também é `Secure` e leva o prefixo `__Host-`. Só o compose local, em `localhost`, desliga isso;
   - a sessão dura no máximo 8 horas, e o token de acesso é renovado quando faltam menos de 30 s.
3. **Mudança só do painel.** Todo `POST` exige as duas coisas:
   - o `Origin` do painel;
   - o cabeçalho `x-csrf-token` igual ao token da sessão.

   É uma defesa a mais além do `SameSite=Strict`. O CORS responde só à origem do painel.
4. **Perfil conferido duas vezes.** O BFF recusa com 403 antes de chamar o serviço. O serviço confere de novo, com o token do próprio usuário. Toda tentativa de ação vai para `audit.actions.v1` com o resultado `ALLOWED`, `DENIED` ou `FAILED`. Na decisão da qualidade, a correlação é a excursão da quarentena, e a tentativa aparece na linha do tempo daquela excursão.
5. **Leituras por rotas fixas, sem proxy genérico.** Cada parâmetro tem regra própria; parâmetro desconhecido recebe 400 e não chega ao serviço.
6. **Eventos ao vivo por SSE (`/api/events`):**
   - cada evento tem id `<processo>:<n>`, e um buffer dos últimos 1.000 eventos atende a reconexão com `Last-Event-ID`;
   - quando o intervalo perdido saiu do buffer ou o id é de outro processo, o servidor envia `resync` e o painel recarrega os dados;
   - há batimento a cada 15 s e o aviso `session-expired` quando a sessão acaba;
   - limites: 3 conexões por sessão e 200 no total; cliente que não lê é desligado com 1 MB pendente;
   - eventos `torre.audit.*` chegam só a `quality` e `manager`;
   - cada processo consome o Kafka num grupo próprio, a partir do fim do tópico, para toda réplica ver todos os eventos.
7. **Limites de requisição por IP:**

   | Rota | Limite |
   | --- | --- |
   | Geral | 600/min |
   | Login | 20/min |
   | Ações | 60/min |
   | Simulador | 30/min |
   | Verificação da trilha | 10/min |

   O corpo é limitado a 16 KB. `X-Forwarded-For` só vale com `TRUST_PROXY=true`, atrás de um proxy conhecido.
8. **Cabeçalhos de segurança em toda resposta:**
   - `Content-Security-Policy: default-src 'none'`;
   - `nosniff`;
   - `X-Frame-Options: DENY`;
   - `no-referrer`;
   - `Cache-Control: no-store`.

   Nenhuma resposta tem cabeçalho `Server`. Os erros saem com textos fixos em português, sem detalhe interno.
9. **TypeScript executado direto pelo Node 26** (remoção de tipos), sem etapa de transpilação. O build da imagem roda `tsc --noEmit` e os testes de unidade, e a imagem final é distroless, sem root.

## Limites

- **Cookie copiado antes do logout.** Como a sessão não fica guardada no servidor, um cookie copiado antes do logout continua valendo até o token de acesso expirar: no máximo 5 minutos no realm de demonstração. Depois disso a renovação falha, porque o logout revogou o *refresh token*. Uma lista de sessões no servidor fecharia essa janela, ao custo de um armazenamento compartilhado.
- **Limites por processo.** Os limites de requisição são contados na memória de cada processo. Com N réplicas, o limite efetivo é N vezes maior. Em produção com várias réplicas, seria preciso um contador compartilhado (Etapa 8).

## Consequências

- O teste de unidade do limite de login achou um defeito real: nenhuma rota tinha limite de requisições. No Fastify 4 em diante, uma rota é montada no momento em que é declarada, e o plugin de limite se prende a esse momento. Como ele ainda não tinha sido carregado, as rotas ficavam sem limite. Agora o app espera os plugins antes de declarar as rotas.
- Os aceites 7 e 8 passam também pelo caminho do navegador, com login real no Keycloak.

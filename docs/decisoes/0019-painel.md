# 0019. Painel (Next.js)

**Data:** 2026-12-23 (Etapa 6). **Situação:** aceita.

## Decisão

1. **Next.js 16.5.3 com React 19.3.1, build de produção** (`output: 'standalone'`), nunca em modo de desenvolvimento. A imagem final é distroless, sem root, com sistema de arquivos somente leitura e 160 MiB de limite.
2. **JavaScript (JSX), não TypeScript, no painel.**
   - O TypeScript 7 (a versão nativa) não oferece mais a API JavaScript que o `next build` usa para ler o `tsconfig`.
   - O pacote 7.1.2 exporta só `lib/version.cjs`; conferido com `npm view typescript@7.1.2 exports`.
   - A borda de segurança, o BFF, continua em TypeScript estrito.
3. **O navegador fala direto com a API do painel (`bff`).**
   - O cookie de sessão é `SameSite=Strict`, e o CORS responde só à origem do painel.
   - O contêiner `web` só entrega as páginas: está apenas na rede `edge` e não alcança a rede interna.
   - A URL da API vem de `BFF_PUBLIC_URL`, lida a cada requisição, não fixada no build.
4. **CSP com nonce por requisição** (`proxy.js`):
   - só os scripts do próprio painel rodam (`'nonce-…' 'strict-dynamic'`);
   - estilo só de arquivo do próprio painel, sem atributo `style` no HTML;
   - `connect-src` limitado ao painel e à API;
   - `frame-ancestors 'none'`;
   - a telemetria do Next.js fica desligada.
5. **Ao vivo:**
   - `EventSource` com credenciais, que reconecta sozinho e envia o último id recebido;
   - sem nenhuma mensagem (evento ou batimento de 15 s) por 35 s, a tela avisa que os dados podem estar desatualizados;
   - `resync` recarrega os dados da tela;
   - `session-expired` volta para o login.

   As telas recarregam quando chega um evento do assunto delas. A temperatura também é relida a cada 5 a 10 s, porque cada leitura não vira evento no barramento.
6. **Situação sempre com texto e ícone**, nunca só com cor. A faixa fixa "Ambiente de demonstração com dados simulados" fica no topo de todas as telas. O layout em grade se adapta ao celular.
7. **Perfil:** os botões aparecem conforme o perfil só por conveniência. Quem decide é o servidor, e uma tentativa fora do perfil recebe 403 e fica na trilha.

## Telas

| Tela | Rota | Conteúdo |
| --- | --- | --- |
| Torre | `/torre` | Zonas com temperatura, situação, excursões abertas, sensores sem sinal, lotes em quarentena e pedidos bloqueados; eventos ao vivo; simulador (só gestão) |
| Zona | `/zonas/{código}` | Gráfico com a faixa permitida e o período fora da faixa; excursões da zona |
| Lotes | `/lotes` | Busca, saldo por posição, validade e situação |
| Quarentena | `/quarentena` | Fila da qualidade com os dados da excursão; liberar ou reprovar com justificativa |
| Pedidos | `/pedidos` | Situação, motivo do bloqueio e ações (separar, expedir, reatender, cancelar) |
| Linha do tempo | `/linha-do-tempo/{excursão}` | Tudo o que aconteceu numa excursão, do sensor à decisão |
| Auditoria | `/auditoria` | Busca na trilha e verificação da cadeia |

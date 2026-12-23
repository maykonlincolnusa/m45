# 0015. Testes de segurança contra vazamento de dados

**Data:** 2026-12-23. **Situação:** aceita.

## Contexto

Numa instalação real, a TORRE guardaria dados de empresas (depositantes, estoque, pedidos, destinos) e de pessoas (usuários e quem decidiu cada quarentena). A demonstração usa dados simulados, mas a proteção precisa ser a mesma de uma instalação com dados reais. Nenhum dado pode sair por porta, rota, log, mensagem de erro, cabeçalho ou domínio não autorizado.

## Decisão

Os testes de segurança têm marcador próprio, `security`, e rodam em todo `scripts/test.sh` e no CI. Cada etapa acrescenta os testes dos serviços que entrega. Um teste de segurança falhando reprova a etapa.

### Acesso e superfície

1. **Portas:** na máquina, só `web`, `bff` e o provedor OIDC, presos a `127.0.0.1`. O teste lê as portas publicadas por `docker` e varre a rede interna à procura de portas abertas fora da lista esperada de cada serviço.
2. **Segmentação de rede:**
   - o banco, o broker e o MQTT não são alcançáveis a partir da rede do painel;
   - os serviços sem necessidade de internet não têm rota de saída.
3. **Autenticação em toda rota:** o teste descobre as rotas de cada serviço e exige 401 sem token em todas, menos `/health/*`. Ele também tenta:
   - token vencido;
   - token assinado por outra chave;
   - token com `alg=none`;
   - audiência errada;
   - emissor errado;
   - perfil insuficiente.

   As leituras internas também passam a exigir token, como defesa em profundidade, sem depender só do isolamento da rede.

### Dados e entradas

4. **Respostas mínimas:**
   - sem token, nenhuma rota revela se um recurso existe;
   - listagens têm limite;
   - o painel só recebe os campos que mostra.

   O acesso por depositante (um usuário enxergar só o próprio estoque) ainda não existe. Quando existir, entra aqui.
5. **Entradas hostis:** em toda borda, o teste envia:
   - injeção SQL;
   - JSON malformado;
   - campos extras e tipos trocados;
   - corpos acima do limite;
   - UUID inválido;
   - Unicode de controle;
   - cabeçalhos forjados.

   A resposta esperada é sempre 4xx limpo, sem pilha de exceção, SQL, caminho de arquivo ou versão de componente.
6. **Logs sem segredo:** depois de toda a suíte, os logs de todos os contêineres são varridos à procura de:
   - cada segredo do `.env`;
   - tokens JWT;
   - cabeçalhos `Authorization`;
   - senhas.

### Mensageria e infraestrutura

7. **Mensageria:**
   - um sensor não publica no tópico de outro;
   - um serviço não lê banco de outro;
   - o papel de aplicação não altera o esquema;
   - a trilha de auditoria não aceita `UPDATE` nem `DELETE`.
8. **Painel e BFF (Etapas 5 e 6):**
   - CORS só para a origem do painel;
   - cabeçalhos de segurança (CSP, HSTS na nuvem, `X-Content-Type-Options`, `Referrer-Policy`);
   - cookie `HttpOnly`, `Secure` e `SameSite`;
   - limite de requisições;
   - varredura dinâmica com OWASP ZAP no modo baseline.
9. **Código e imagens no CI:** gitleaks, Trivy (imagens e configuração), CodeQL e auditoria de dependências de cada linguagem.
10. **Nuvem (Etapa 8):** Trivy em modo de configuração no Terraform e nos manifestos. Também ficam verificados:
    - nenhum recurso público por padrão;
    - discos e backups cifrados;
    - TLS em toda entrada.

## Consequências

- Os testes de segurança tomam tempo de suíte e de CI. É o preço aceito.
- O repositório não declara conformidade com nenhuma norma. Os testes mostram o que é verificado, e o [modelo de ameaças](../ameacas.md) mostra o que ainda não é.

# Progresso da Fase 1

| Etapa | Situação | Data |
| --- | --- | --- |
| 0. Verificação e plano | Concluída; aguardando teste do usuário | 2026-12-23 |
| 1. Base | Não iniciada | |
| 2. Telemetria | Não iniciada | |
| 3. Estoque | Não iniciada | |
| 4. Pedidos | Não iniciada | |
| 5. Auditoria e BFF | Não iniciada | |
| 6. Painel e cena completa | Não iniciada | |
| 7. Endurecimento e README | Não iniciada | |
| 8. Azure | Só após "pode preparar a Azure" | |

## Etapa 0: verificação e plano

### Feito

- Ambiente verificado: Docker, RAM, disco, portas, arquitetura da VM e swap.
- Versões estáveis atuais consultadas nas fontes oficiais e fixadas ([0001](decisoes/0001-versoes.md)).
- Orçamento de memória por contêiner ([0002](decisoes/0002-orcamento-de-memoria.md)).
- Plano, arquitetura e árvore de pastas ([plano-fase-1.md](plano-fase-1.md)).
- Escopo ajustado com o usuário: uma instalação por empresa (não SaaS), depositante no modelo, núcleo neutro e alimentício como Fase 2 ([0004](decisoes/0004-escopo-depositante-e-nucleo-neutro.md)).
- `CLAUDE.md` e o script `scripts/check-env.sh`.

### Teste: saída real de `scripts/check-env.sh` (2026-12-23 10:23)

```text
== Host ==
  [ok]    arquitetura arm64
  [ok]    RAM física: 8 GiB
  [ok]    disco livre: 37 GiB
  [ok]    git version 2.54.0 (Apple Git-157)
  [ok]    bash 3.2.57(1)-release
== Docker ==
  [ok]    Docker Engine 29.8.2
  [ok]    Docker Compose version v5.5.1
  [ok]    VM do Docker em aarch64 (nativo)
  [ok]    memória da VM: 3916 MiB
  [ok]    CPUs da VM: 6
== Outros contêineres em execução (fora do projeto torre) ==
  [ok]    nenhum
== Portas no host (127.0.0.1) ==
  [ok]    porta 3000 livre
  [ok]    porta 4000 livre
  [ok]    porta 8180 livre

Resultado: 0 falha(s), 0 aviso(s).
exit=0
```

Swap da VM, lido em `/proc/meminfo` de um contêiner descartável: `SwapTotal: 1048572 kB`.

### Memória (`docker stats`)

Ainda não há contêineres da TORRE; a primeira medição será no fim da Etapa 1.

### Como testar

1. Rode `scripts/check-env.sh` e confira se termina com `0 falha(s)`.
2. Confira no Docker Desktop as configurações da seção 2 do plano (memória 4 GB, Rosetta desligado).
3. Revise as versões, o escopo e a árvore de pastas no plano.

### Pendências para a Etapa 1

- Medir o Keycloak com heap limitado; se passar de 640 MiB, propor alternativa antes de trocar.
- Fixar os digests das imagens base ao escrever os Dockerfiles.

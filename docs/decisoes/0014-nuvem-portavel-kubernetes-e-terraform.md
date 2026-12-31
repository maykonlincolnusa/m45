# 0014. Nuvem portável: Kubernetes e Terraform

**Data:** 2026-12-23. **Situação:** aceita. Substitui o escopo "implantação na Azure" da Etapa 8.

## Contexto

A TORRE é uma instalação por empresa ([0004](0004-escopo-depositante-e-nucleo-neutro.md)). Cada empresa já tem sua nuvem: Azure, AWS, Google Cloud ou Oracle Cloud. Amarrar a implantação a um provedor limita a demonstração. O que se quer mostrar é que a mesma solução sobe em qualquer um deles, com o mesmo código e as mesmas imagens.

## Decisão

1. **Kubernetes como alvo comum.** Um único chart Helm (`deploy/helm/torre`) descreve todos os serviços:
   - Deployments com `/health/live` e `/health/ready`;
   - limites de memória iguais aos do compose;
   - contêineres sem root, sistema de arquivos somente leitura e Pod Security `restricted`;
   - NetworkPolicy negando por padrão;
   - entrada só para `web`, `bff` e o provedor OIDC.

   As diferenças entre provedores ficam em arquivos de valores (`values-aks.yaml`, `values-eks.yaml`, `values-gke.yaml`, `values-oke.yaml`): classe de disco, anotações do balanceador e identidade da carga.
2. **Terraform por provedor, mesma forma.** O módulo de cada provedor fica em `deploy/terraform/modules/<provedor>` e cria:
   - rede;
   - cluster pequeno;
   - registro de imagens;
   - cofre de segredos.

   Todos os módulos têm as mesmas entradas e saídas, e a camada de cima (`deploy/terraform/envs/<provedor>`) só escolhe o módulo.
3. **Dados em dois modos.**
   - **Interno (padrão):** PostgreSQL com TimescaleDB e o broker Kafka rodam no próprio cluster, em StatefulSets. Esse modo funciona igual em qualquer provedor.
   - **Gerenciado (opcional):** o serviço gerenciado do provedor, só onde for compatível com as restrições já seguidas: TimescaleDB apenas com hypertable e `time_bucket`, 7 tópicos, com teto de 10 ([0023](0023-patio-e-docas.md)), sem compaction e sem transações Kafka. A compatibilidade de cada provedor é conferida na documentação oficial antes de entrar no código.
4. **Nada é aplicado sem confirmação.** O CI e os scripts rodam:
   - `terraform fmt` e `terraform validate`, sem backend e sem credencial;
   - `helm lint`;
   - validação dos manifestos gerados contra os esquemas do Kubernetes;
   - Trivy em modo de configuração.

   Criar recurso em qualquer nuvem exige confirmação explícita, com estimativa de custo apresentada antes.
5. **Configuração só por variável de ambiente**, como já é no compose. A mesma imagem roda no compose local e em qualquer cluster.

## Consequências

- A Etapa 8 passa a ser "nuvem portável". Ela tem três partes:
  1. o chart Helm, validado localmente;
  2. o Terraform dos 4 provedores, validado sem aplicar;
  3. a aplicação num provedor escolhido, só com confirmação e custo apresentado.
- Subir o chart num cluster local (kind) depende de caber nos 4 GB da VM do Docker. Isso será medido. Se não couber, a validação fica estática e isso será dito.
- Versões do Terraform, dos provedores e do Helm serão fixadas na fonte oficial no início da Etapa 8, sem `latest`.

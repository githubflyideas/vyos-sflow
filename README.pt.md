<p align="center">
  <picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/vyos-sflow-logo-dark.png"><img src="docs/images/vyos-sflow-logo.png" alt="logotipo do vyos-sflow" width="420"></picture>
</p>

[English](README.md) · [简体中文](README.zh.md) · [हिन्दी](README.hi.md) · [Español](README.es.md) · [العربية](README.ar.md) · [Français](README.fr.md) · [বাংলা](README.bn.md) · **Português** · [Русский](README.ru.md) · [Bahasa Indonesia](README.id.md) · [اردو](README.ur.md) · [Deutsch](README.de.md) · [日本語](README.ja.md) · [Tiếng Việt](README.vi.md) · [한국어](README.ko.md) · [繁體中文](README.zh-TW.md)

# vyos-sflow
<img width="1280" height="720" alt="vyos-sflow: baixe, execute e abra o painel" src="docs/images/vyos-sflow-quickstart.gif" />

Análise local de tráfego sFlow para VyOS e Linux. Veja a largura de banda, os principais emissores e os registros de fluxo recentes no navegador ou por SSH.

**▶ [Experimente a demonstração ao vivo (somente leitura, tráfego simulado)](https://githubflyideas.github.io/vyos-sflow/demo/)**

[Início rápido](#início-rápido) · [Mais configurações](#mais-configurações) · [Visualização no terminal](#visualização-temporária-no-terminal-tui) · [Capturas de tela](#capturas-de-tela) · [Manual do usuário](docs/MANUAL.md) · [Instalação como serviço](docs/VYOS.md)

[Buy Me a Coffee](https://www.buymeacoffee.com/route66traffic66) — se o vyos-sflow for útil para você, pode apoiar o projeto aqui.

| Recurso | Detalhes |
| --- | --- |
| Web | Largura de banda, tráfego das interfaces a partir dos contadores do próprio dispositivo, rankings de clientes/servidores e registros de fluxo; cinco temas, do claro ao escuro |
| TUI | Um comando para uma visualização temporária por SSH |
| History | Registros de fluxo por 2 dias (48 horas); menos quando o disco fica curto. Rankings por host, aplicativo, protocolo para cada um dos dias de 2 a 7 dias atrás quando você define `retention-days`, e totais por hora por serviço de porta por 120 dias. Os resumos por trás deles têm tamanho limitado, então o banco de dados não pode encher o disco. Armazenado com DuckDB™ |
| Texto da interface | 15 idiomas de interface |
| Compilação | Linux amd64, incluindo VyOS |

## Início rápido

É novo aqui? Estes três passos são tudo de que você precisa. Todo o resto desta página é opcional e fica abaixo da linha.

### 1. Ative a amostragem de tráfego

Conecte-se ao roteador por SSH. Substitua `eth0` pela interface que você quer monitorar e `ROUTER_IP` pelo endereço IPv4 dessa interface. Encontre-o com `ip -4 addr show dev eth0`. Pule este passo se o sFlow já envia para `127.0.0.1:6343`.

```sh
configure
set system sflow interface eth0
set system sflow agent-address ROUTER_IP
set system sflow sampling-rate 1000
set system sflow polling 30
set system sflow server 127.0.0.1 port 6343
commit
save
exit
```

### 2. Baixe e execute

Em um diretório com permissão de escrita no roteador:

```sh
curl -fLO https://github.com/githubflyideas/vyos-sflow/releases/download/v1.5.18/vyos-sflow-1.5.18-linux-amd64.tar.gz &&
curl -fLO https://github.com/githubflyideas/vyos-sflow/releases/download/v1.5.18/SHA256SUMS &&
sha256sum --ignore-missing -c SHA256SUMS &&
tar -xzf vyos-sflow-1.5.18-linux-amd64.tar.gz &&
cd vyos-sflow-1.5.18-linux-amd64 &&
./vyos-sflow serve
```

No prompt do endereço Web, os endereços LAN deste roteador são listados primeiro: digite o número de um deles para abrir o painel a partir da sua rede. Pressione **Enter** para mantê-lo apenas nesta máquina (`127.0.0.1`); escolha `0.0.0.0` só se você realmente quiser todas as interfaces. Sem terminal (scripts, pipes) não há prompt e a interface Web fica em `127.0.0.1`.

Ao iniciar, ele pergunta duas vezes: essa era o endereço Web. A segunda é o endereço sFlow — apenas pressione **Enter**, pois o sFlow deste roteador vai para `127.0.0.1`. Escolha o IP LAN ali só se outro dispositivo enviar sFlow para esta máquina.

Quer que a página History classifique cada dia de 2 a 7 dias atrás? Execute `./vyos-sflow serve -retention-days 7` em vez de `./vyos-sflow serve` (qualquer valor de 3 a 7; veja [Dias do histórico](#quantos-dias-a-página-history-classifica)).

### 3. Abra o painel

Abra **`http://ROUTER_IP:8066`** no navegador, usando o IP que você digitou. Se a página não abrir, verifique o firewall do VyOS: permita TCP 8066 (Web) e UDP 6343 (sFlow) para o próprio roteador. Se você manteve `127.0.0.1`, primeiro abra um túnel SSH no seu computador com `ssh -N -L 8066:127.0.0.1:8066 SSH_USER@ROUTER_IP` e depois abra `http://127.0.0.1:8066`. Entre com **`admin` / `tryvyossflow66`**, troque a senha e depois abra **Overview** ou **Top**. Os gráficos se preenchem conforme o tráfego amostrado chega; **Sources** ajuda a diagnosticar um gráfico vazio.

É só isso: agora você tem gráficos de tráfego, principais clientes e servidores e registros de fluxo. Mantenha o terminal aberto enquanto ele roda; pressione `Ctrl+C` para parar.

---

## Mais configurações

Para quando você quer mais do que o início rápido: por quanto tempo o histórico é mantido, parar e reiniciar, segurança e Docker.

### Parar e reiniciar, onde os dados ficam

**Parar e reiniciar:** mantenha este terminal ou sessão SSH aberto enquanto roda. Pressione `Ctrl+C` para parar; execute `./vyos-sflow serve` a partir do mesmo diretório para continuar. As contas e o histórico ficam armazenados em `./vyso_sflow_data` — guarde esta pasta. (A grafia `vyso` é histórica e mantida de propósito para que os dados existentes sejam encontrados após uma atualização.)

> [!WARNING]
> A interface Web (TCP `8066`) escuta em `127.0.0.1`, a menos que você escolha um endereço no prompt ou com `-addr`/`VYOS_SFLOW_ADDR`. O sFlow em UDP `6343` escuta em todas as interfaces para que um roteador em outro host possa alcançá-lo; quando o exportador é este roteador, use `-listen 127.0.0.1:6343`; caso contrário, restrinja o UDP com seu firewall. O sFlow é recebido de **um dispositivo**: o primeiro endereço que o envia (`127.0.0.1` para este próprio roteador). Datagramas de qualquer outro endereço são descartados e contados na página Sources. Para trocar para outro dispositivo, use **Accept another UDP source** na página Data cleanup. O lugar nunca é liberado sozinho: se a origem aceita ficar silenciosa por mais de uma hora enquanto outras origens estão sendo recusadas, as páginas avisam em vez de deixar a coleta morta em silêncio. Troque a senha padrão antes de expor a interface Web em qualquer lugar. HTTP não é criptografado; [TLS é opcional](docs/VYOS.md). Versões até 1.2.5 ligavam a interface Web a todas as interfaces por padrão; veja o [registro de alterações](CHANGELOG.md).

### Quantos dias a página History classifica

Os registros de fluxo são sempre mantidos por 2 dias (48 horas). A página History também pode classificar hosts, aplicativos, protocolos para cada um dos dias de 2 a 7 dias atrás; defina `retention-days` com quantos dias para trás você quer, de 3 a 7. O padrão é 2, que não mostra nenhuma aba de dia. O número é a aba mais antiga: 5 dá os dias de 2, 3, 4 e 5 dias atrás. Os totais por hora por trás disso são pequenos: algumas linhas por host, aplicativo, protocolo a cada hora, não uma por fluxo. Hoje e ontem são sempre classificados por padrão.

**Executando o binário diretamente** (passo 2 acima), 7 dias para trás:

```sh
./vyos-sflow serve -retention-days 7
```

**Instalado como serviço** ([docs/VYOS.md](docs/VYOS.md)): em `/config/vyos-sflow/service.env`, troque `VYOS_SFLOW_RETENTION_DAYS=2` por `VYOS_SFLOW_RETENTION_DAYS=7` (adicione a linha se seu arquivo não a tiver) e depois execute `sudo systemctl restart vyos-sflow.service`.

**Docker:** adicione `-e VYOS_SFLOW_RETENTION_DAYS=7`, como no segundo comando em [Executar com Docker](#executar-com-docker).

Aumentar o número depois mantém tudo. Diminuí-lo apaga os rankings mais antigos que o novo número, então ele pede `-accept-48h-retention` (ou `VYOS_SFLOW_ACCEPT_48H_RETENTION=true`) uma vez; faça backup do diretório de dados antes.

### Executar com Docker

A imagem oficial do contêiner é publicada no GitHub Container Registry. Ela executa o mesmo binário estático Linux amd64, com contas e histórico mantidos em um volume nomeado para sobreviverem à substituição do contêiner.

**2 dias de detalhe de fluxo (48 horas), o padrão:**

```sh
# HOST_IP: an address of this host (its LAN address; 127.0.0.1 keeps a port to this machine only).
# Never publish these ports on a public address.
docker run -d --name vyos-sflow \
  -p HOST_IP:8066:8066 -p HOST_IP:6343:6343/udp \
  -v vyos-sflow-data:/data \
  -e VYOS_SFLOW_PASSWORD='choose-a-password' \
  ghcr.io/githubflyideas/vyos-sflow:latest
```

**Rankings dia a dia na página History**, aqui para 7 dias para trás. A única diferença é a linha `VYOS_SFLOW_RETENTION_DAYS=7` (qualquer valor de 3 a 7); os registros de fluxo continuam em 48 horas:

```sh
# HOST_IP: an address of this host (its LAN address; 127.0.0.1 keeps a port to this machine only).
# Never publish these ports on a public address.
docker run -d --name vyos-sflow \
  -p HOST_IP:8066:8066 -p HOST_IP:6343:6343/udp \
  -v vyos-sflow-data:/data \
  -e VYOS_SFLOW_PASSWORD='choose-a-password' \
  -e VYOS_SFLOW_RETENTION_DAYS=7 \
  ghcr.io/githubflyideas/vyos-sflow:latest
```

Execute um dos dois. Só valores de 2 a 7 são aceitos. Para mudar um contêiner existente, remova-o (`docker rm -f vyos-sflow`) e execute o outro comando com o mesmo volume: ir para mais dias mantém tudo; ir para menos dias também precisa de `-e VYOS_SFLOW_ACCEPT_48H_RETENTION=true`, porque os rankings por hora com mais de 2 dias são então apagados de vez (faça backup do volume antes).

Abra `http://HOST_IP:8066` e entre como `admin` com a senha que você definiu. A senha precisa de pelo menos 12 caracteres e só vale para um volume novo; um volume existente mantém suas contas. Aponte o sFlow do seu roteador para UDP 6343 no host; o primeiro dispositivo que envia é o único aceito. O banco de dados está incorporado ao volume de dados, então não há servidor de banco de dados separado para instalar ou executar. Fixe uma versão em vez de `latest` se preferir, por exemplo `ghcr.io/githubflyideas/vyos-sflow:1.5.18`.

### Visualização temporária no terminal (TUI)

Para uma olhada rápida por SSH, execute um comando:

```sh
./vyos-sflow tui
```

- **Nenhum serviço local rodando:** inicia um coletor sFlow temporário e abre o painel no terminal. Não é preciso comando `serve` separado, navegador ou instalação de serviço.
- **Serviço local já rodando:** conecta-se a ele usando suas credenciais locais em vez de iniciar um segundo coletor. Um serviço conta como rodando quando o diretório de dados (`./vyso_sflow_data`, ou `VYOS_SFLOW_DATA`) contém o endereço que o serviço escreveu ao iniciar e esse endereço responde, ou quando algo escuta em `127.0.0.1:8066`. `-data`, `-url` sempre se conectam a um serviço existente.
- **Sair com `q` ou `Ctrl+C`:** fecha a TUI e qualquer coletor temporário que ela iniciou. Um serviço existente continua rodando.

O histórico da TUI autônoma dura só aquela sessão. Seus dados temporários são removidos ao sair; contas existentes e `./vyso_sflow_data` não são apagados. Continue usando `serve` ou o serviço de sistema opcional quando quiser coleta contínua e histórico persistente.

Pressione `?` para ajuda de teclado. A visualização no terminal roda no próprio roteador, por SSH, e se liga ao serviço ali com o token do próprio serviço; `-data DIR` nomeia o diretório de dados do serviço quando não é o padrão. De outra máquina, use a página Web. Opções explícitas de conexão nunca iniciam um coletor substituto se a conexão falhar.

### API para scripts

Tudo o que as páginas mostram também é uma API JSON em `/api/v1` (a grafia antiga `/api` de cada rota ainda funciona). Nenhuma configuração a ativa: na primeira inicialização, o serviço escreve dois tokens de API no diretório de dados, `api-token` (leitura e escrita) e `api-token-readonly` (somente leitura, para entregar a um sistema de monitoramento). Envie um como token bearer:

```sh
curl -H "Authorization: Bearer $(cat ./vyso_sflow_data/api-token-readonly)" \
  http://127.0.0.1:8066/api/v1/status
```

O token somente leitura só pode ler; as chamadas de administrador continuam fechadas para ele. A descrição completa é servida em `/api/v1/openapi.json` e mantida em [docs/openapi.json](docs/openapi.json); o [manual](docs/MANUAL.md) tem os detalhes.

## Entendendo os números

| Visualização | O que os números significam |
| --- | --- |
| Overview | Os indicadores principais cobrem todo o tráfego no intervalo selecionado. Minutos sem dados registrados ficam como lacunas no gráfico, não desenhados como zero, e totais de um período com tais minutos são marcados como *partial data*. As direções de entrada/saída do gráfico são relativas ao exportador e à interface exibidos, não automaticamente a um link WAN. O tráfego das interfaces vem dos contadores de interface do próprio dispositivo (os mesmos valores que o SNMP lê). |
| TOP | Os 33 principais clientes e os 33 principais servidores são duas perspectivas sobre o mesmo tráfego. Os papéis são inferidos; não some as duas listas. O total de todo o tráfego também inclui entradas fora do ranking. |
| Registros de fluxo | Os registros mais novos primeiro, 100 por página, em no máximo 24 horas, mesmo com uma seleção global de 48 horas. A página mostra a janela efetiva. O multiplicador estimado é a taxa de amostragem efetiva medida; não é a proporção de amostragem configurada no roteador. |
| Diagnósticos | A reconciliação de interfaces compara os contadores de cada interface com o que as amostras somam; uma direção longe de 100% geralmente não é amostrada no dispositivo. |

## Capturas de tela

Estas capturas mostram o aplicativo rodando, em vez de maquetes de interface.

### Painel Web

Captura nativa no VyOS da v1.2.9: o sFlow do próprio roteador amostra downloads reais a 1 em 1000, em uma ISO live rolling VyOS 2026.10.30 em uma VM. Nada é simulado ou editado; a VM perde alguns pacotes sFlow no recebimento, o que a página de diagnósticos relata.

![Overview no VyOS](docs/images/screenshots/vyos/web-overview.png)

<details>
<summary>Veja rankings de clientes/servidores, registros de fluxo e reconciliação de interfaces</summary>

**Rankings de clientes e servidores**

![Principais emissores TOP no VyOS](docs/images/screenshots/vyos/web-top.png)

**Registros de fluxo recentes**

![Registros de fluxo no VyOS](docs/images/screenshots/vyos/web-records.png)

**Reconciliação de interfaces**

![Diagnósticos com reconciliação de interfaces no VyOS](docs/images/screenshots/vyos/web-sources.png)


</details>

### Interface do terminal

Um terminal Linux real executando a v1.2.9 com sFlow sintético enviado ao coletor:

![Interface do terminal mostrando os principais hosts Top](docs/images/screenshots/v1.2.9/tui-top.png)

## Instalação opcional

Quer inicialização automática? [Instale como serviço](docs/VYOS.md). Caso contrário, continue executando o programa diretamente.

[Configuração](docs/VYOS.md) · [Manual do usuário](docs/MANUAL.md) · [Compatibilidade e validação](docs/VALIDATION.md) · [Segurança e verificação de um download](SECURITY.md)

## Roteiro

- Reescrita em Rust — programada.

## Licença e marcas registradas

O vyos-sflow é licenciado sob a **[Apache License 2.0](LICENSE)**. Mantenha o arquivo [NOTICE](NOTICE) nas redistribuições. O vyos-sflow é derivado do [Traffic66](https://github.com/githubflyideas/traffic66) pelo mesmo titular de direitos autorais; os arquivos de licença herdados do Traffic66 em commits anteriores foram substituídos pela Apache-2.0. [upstream-manifest.json](upstream-manifest.json) é um registro histórico de procedência dos arquivos upstream na época da derivação, incluindo aqueles antigos arquivos de licença; seus hashes são mantidos intencionalmente inalterados.

A licença não concede direitos de marca registrada. Os nomes "vyos-sflow" e "Traffic66" e o logotipo do projeto são reservados; veja [TRADEMARKS.md](TRADEMARKS.md). Licenças e avisos de terceiros estão listados em [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).

**DuckDB é uma marca registrada da DuckDB Foundation.** Este projeto usa o DuckDB como banco de dados incorporado. Não é um produto oficial DuckDB e não é afiliado, patrocinado ou endossado pela DuckDB Foundation. O DuckDB é distribuído sob a licença MIT; licenças de software não concedem direitos sobre marcas ou logotipos do DuckDB.

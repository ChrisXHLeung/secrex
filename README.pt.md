# Secrex

[English](README.md) · [中文](README.zh-CN.md) · [日本語](README.ja.md) · [한국어](README.ko.md) · [Français](README.fr.md) · Português · [Español](README.es.md) · [Deutsch](README.de.md) · [Italiano](README.it.md)

Envie uma senha, uma nota ou um arquivo ou pasta pequena que só pode ser aberto uma vez. Tudo é criptografado no seu computador antes do envio, e o servidor guarda apenas o conteúdo criptografado.

Este repositório contém dois programas de código aberto ([MIT](LICENSE)):

- **CLI** ([`cli/`](cli/)): o comando `secrex`, usado no terminal. Com ele, o remetente criptografa e envia o conteúdo, e o destinatário o abre e descriptografa.
- **Servidor** ([`server/`](server/)): um programa que você executa no seu próprio servidor Linux, como arquivo único ou em um contêiner Docker. Ele guarda o conteúdo criptografado, entrega-o uma única vez e o exclui. Não tem contas, e-mail, páginas web nem interface de administração.

**Por padrão, a CLI se conecta a `secrex.scaletag.top`. Com `--host`, você indica o seu próprio servidor.** `secrex.scaletag.top` é um serviço de código fechado com [recursos extras](#o-serviço-de-código-fechado-secrexscaletagtop). Os exemplos abaixo usam o seu próprio servidor, com o nome de domínio `secrex.example.com`: [Executar seu próprio servidor](#executar-seu-próprio-servidor).

## Instalação

O remetente e o destinatário executam este comando, que instala a CLI deste repositório. Depois, [`secrex --update`](docs/CLI_GUIDE.md#update-and-uninstall) a substitui pela versão mais recente.

```sh
curl -fsSL https://secrex.scaletag.top/cli/install.sh | bash
```

Execute-o no Git Bash ou no WSL no Windows (x64), ou no terminal no Linux (x64) ou em um Mac com chip Apple. Se a última linha começar com `Open a new terminal`, abra um novo terminal em seguida. `secrex version` mostra a versão instalada. [Mais sobre a instalação](docs/CLI_GUIDE.md#install)

## Enviar com um código

Duas pessoas estão resolvendo um problema juntas, e uma delas precisa de uma senha que a outra tem. O destinatário executa este comando e o deixa em execução:

```sh
secrex receive --wait --host secrex.example.com
```

Ele mostra um código (`Code`):

```text
Code: ABCD-EFGH-2345.0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
It works for one secret, until 2030-01-01T09:15:00Z. The sender runs:

  secrex send --to-code ABCD-EFGH-2345.0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef --host secrex.example.com

Waiting for the secret. Press Ctrl+C to stop.
```

O destinatário passa o código ao remetente, que executa o comando mostrado:

```sh
secrex send --to-code ABCD-EFGH-2345.0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef --host secrex.example.com
```

O remetente digita o texto, que aparece alguns segundos depois no terminal do destinatário. Não é preciso informar senha nem ID. O código vale por 15 minutos, ou por 1 hora com `--expires 1h`. Para enviar um arquivo ou uma pasta, adicione `--attach certificates`. Detalhes: [Enviar com um código](docs/CLI_GUIDE.md#send-with-a-code)

## Usar um menu

Em um terminal, `secrex -it` pergunta tudo passo a passo:

```sh
secrex -it --host secrex.example.com
```

```text
Secrex 1.2.3 - secrex.example.com
Mode: basic - accounts exist only on secrex.scaletag.top

  1) Send      With a password, a code, or a public key
  2) Receive   Open a secret, or wait for one
  3) Account   Status, API token, and keys
  4) More      Cancel a secret, or close a reading session
  q) Quit

Choose [1]:
```

Por exemplo, para enviar um texto com uma senha, escolha `1` (Send, enviar) e siga 3 passos:

1. **How will they open it? (Como a pessoa vai abrir?)** Escolha `1` (Give them a password, dar uma senha). O Secrex cria uma senha aleatória.
2. **What do you send? (O que você envia?)** Escolha `1`, digite o texto e pressione Ctrl+D duas vezes.
3. **Check and confirm (Conferir e confirmar)** Digite `y` para enviar. `o` abre as opções, por exemplo quando o segredo expira.

Depois, o menu mostra o ID, a senha (uma única vez) e o comando para o destinatário.

Esc volta uma tela, mesmo enquanto você digita. Backspace apaga um caractere. Em uma lista numerada, `b` também volta.

Com um token de API do [serviço de código fechado](#o-serviço-de-código-fechado-secrexscaletagtop), o menu oferece mais recursos. Detalhes: [Usar o menu](docs/CLI_GUIDE.md#use-the-menu)

## Exemplo: enviar um certificado pela CI

Um job de CI criou um certificado com o Let's Encrypt na pasta `certificates`. Ele envia a pasta:

```sh
secrex send --attach certificates --host secrex.example.com --json > secrex.json
```

`secrex.json` passa a ter o ID (`id`) e uma nova senha aleatória (`password`). O destinatário precisa dos dois. Se for uma pessoa, ela executa este comando e digita a senha:

```sh
secrex receive EXAMPLE-ID-NOT-REAL-0A --host secrex.example.com
```

O destinatário também pode ser um job de CI, com o ID na variável `SECREX_ID` e a senha em `SECREX_KEY`. A CLI lê `SECREX_KEY` automaticamente:

```sh
secrex receive "$SECREX_ID" --host secrex.example.com --attachments-dir received
```

Os arquivos ficam então em `received/certificates`. Workflows completos dos dois jobs: [Usar o Secrex na CI](docs/CI.md)

## Enviar e abrir manualmente

Você não precisa de uma conta. Execute:

```sh
secrex send --host secrex.example.com
```

Digite ou cole o texto e pressione Ctrl+D duas vezes. Se você acabou de pressionar Enter e está em uma linha nova, uma vez basta:

```text
Type or paste the text, then press Ctrl+D to send (twice if not on a new line) or Ctrl+C to cancel.
Guest Wi-Fi password: example-only-1234
Share URL:   https://secrex.example.com/secrex/EXAMPLE-ID-NOT-REAL-0A
Expires at:  2030-01-01T10:00:00Z
Password:    EXAMPLE-PASSWORD-NOT-REAL-00000000000000000
Revoke code: EXAMPLE-ID-NOT-REAL-0A.EXAMPLE-REVOKE-CODE-NOT-REAL-00000000000000
Secret ID:   EXAMPLE-ID-NOT-REAL-0A
```

O destinatário precisa do `Secret ID` e do `Password`. O `Share URL` contém o ID, e `secrex receive` o aceita no lugar do ID. Não é uma página web: no seu próprio servidor, um navegador mostra apenas `{"error":"Endpoint not found."}`. Abaixo dessas linhas, o Secrex também mostra o comando que o destinatário executa:

```sh
secrex receive EXAMPLE-ID-NOT-REAL-0A --host secrex.example.com
```

O destinatário digita a senha como chave de extração (extraction key). Ela não aparece na tela. Em seguida, ele vê o texto:

```text
Extraction key or password (input is hidden):
Guest Wi-Fi password: example-only-1234
Decrypted secret (text: 39 bytes, attachments: 0, saved: 0). Session expires at 2030-01-01T09:20:00Z.
```

Um segredo (o conteúdo que você envia) só pode ser aberto uma vez. O texto é mostrado, mas não é salvo. Errar a senha não gasta o segredo. Um arquivo ou uma pasta em anexo é salvo em uma nova pasta com a data e a hora no nome, como `secrex-20300101-091500`. O título também é salvo ali. Ele é um texto curto, de até 120 caracteres, que o remetente pode adicionar a partir de um arquivo com `--title-file title.txt`.

Para enviar um arquivo ou uma pasta em vez de digitar um texto, o remetente adiciona `--attach`:

```sh
secrex send --attach certificates --host secrex.example.com
```

## Enviar para uma chave pública, sem senha

O destinatário cria um par de chaves uma única vez:

```sh
secrex keygen
```

```text
Private key: saved to /home/sam/.config/secrex/identity.txt (0600)
Public key:
age1pq1EXAMPLE-PUBLIC-KEY-NOT-REAL
```

A chave pública real é uma linha com cerca de 2.000 caracteres. O destinatário a entrega ao remetente, por exemplo em um arquivo. O remetente usa a própria chave ou o caminho do arquivo, aqui `partner.pub`, e envia a pasta `certificates`:

```sh
secrex send --to-key partner.pub --attach certificates --host secrex.example.com
```

No lugar de uma senha, a saída tem uma linha `Public keys:`. O destinatário precisa apenas do ID e executa um comando, que encontra a chave privada automaticamente:

```sh
secrex receive EXAMPLE-ID-NOT-REAL-0A --host secrex.example.com
```

As chaves criadas por `secrex keygen` são chaves híbridas pós-quânticas (ML-KEM-768 com X25519). O Secrex só criptografa para chaves desse tipo. Mais: [Chaves públicas](docs/CLI_GUIDE.md#public-keys)

## Revogar um segredo

O remetente anexou a pasta errada, e ninguém abriu o segredo ainda. Ele salva no arquivo `revoke.txt` o código de revogação mostrado por `secrex send`, apenas o código, sem as palavras `Revoke code:`, e executa:

```sh
secrex revoke --revoke-file revoke.txt --host secrex.example.com
```

O Secrex mostra `Unopened secret revoked.`, e o segredo não pode mais ser aberto. Isso não funciona depois que ele foi aberto. Detalhes: [Revogar um segredo](docs/CLI_GUIDE.md#cancel-a-secret)

## Executar seu próprio servidor

Com o seu próprio servidor, é possível enviar texto (até 12.000 bytes) e arquivos (até 5 MiB compactados) com uma senha, uma chave pública ou um código, escolher quando um segredo expira (15 minutos, 1 hora, 1 dia ou 7 dias) e revogá-lo. Qualquer pessoa que consiga acessar o servidor pode usá-lo.

Você precisa de um servidor Linux com processador x64 ou ARM64 e de um nome de domínio que aponte para ele, com as portas 80 e 443 abertas. Os comandos usam `curl` e `openssl`. Substitua `secrex.example.com` pelo seu nome de domínio.

### 1. Criar a configuração

Este comando cria o arquivo `.env` com o seu endereço e uma nova chave aleatória para o banco de dados. As duas formas de executar o servidor usam esse arquivo:

```sh
(umask 077; printf 'PUBLIC_ORIGIN=https://secrex.example.com\nDB_ENCRYPTION_KEY=%s\n' "$(openssl rand -hex 32)" > .env)
```

### 2. Iniciar o servidor

Escolha uma forma e execute os comandos dela na pasta que contém `.env`.

**Como arquivo único.** Baixe o programa, torne-o executável e inicie-o. Estes comandos são para x64, em que `uname -m` mostra `x86_64`. Para ARM64, em que ele mostra `aarch64`, escreva `secrex-server-linux-arm64` no final do endereço:

```sh
curl -fL -o secrex-server https://github.com/ChrisXHLeung/secrex/releases/latest/download/secrex-server-linux-amd64
chmod +x secrex-server
./secrex-server --env-file .env
```

Ele mostra `Secrex server listening on 127.0.0.1:9999` e fica em execução neste terminal até você pressionar Ctrl+C. Também pode parar quando você fecha o terminal. Para mantê-lo em segundo plano e iniciá-lo junto com o computador, [execute-o como serviço](docs/SELF_HOSTING.md#run-the-single-file-as-a-service). Os dados ficam na pasta `data`.

**Em um contêiner.** Você precisa do Docker e do Git. Crie a imagem, o que leva vários minutos na primeira vez:

```sh
git clone https://github.com/ChrisXHLeung/secrex.git
docker build -t secrex ./secrex
```

Depois, inicie o contêiner. Ele é executado em segundo plano, e os dados ficam no volume `secrex-server-data`:

```sh
docker run -d --name secrex --restart unless-stopped \
  --publish 127.0.0.1:9999:9999 \
  --env-file .env \
  --volume secrex-server-data:/var/lib/secrex/data \
  --read-only --tmpfs /tmp:rw,noexec,nosuid,size=64m \
  --cap-drop=ALL --security-opt=no-new-privileges:true \
  secrex
```

### 3. Verificar

Execute isto no servidor. Com o arquivo único, use um segundo terminal:

```sh
curl http://127.0.0.1:9999/readyz
```

A resposta contém `"status":"ok"`.

### 4. Adicionar HTTPS

Este passo é obrigatório, porque a CLI só se conecta por HTTPS. O Caddy é um programa que recebe as conexões HTTPS para o seu nome de domínio e as repassa para a porta 9999. Ele obtém automaticamente o certificado necessário para o HTTPS.

[Instale o Caddy](https://caddyserver.com/docs/install) 2.10.0 ou posterior com o pacote para o seu sistema. `caddy version` mostra a versão. Em sistemas que não sejam Debian nem Ubuntu, inicie-o com `sudo systemctl enable --now caddy`. O arquivo `/etc/caddy/Caddyfile`, que vem com o pacote, contém um site de exemplo. Substitua todo o conteúdo por estas três linhas. Se o Caddy já atende sites seus, adicione as linhas no final em vez disso:

```caddyfile
secrex.example.com {
    reverse_proxy 127.0.0.1:9999
}
```

Faça o Caddy ler o arquivo de novo:

```sh
sudo systemctl reload caddy
```

Verifique o servidor pelo nome de domínio:

```sh
curl https://secrex.example.com/readyz
```

A resposta contém `"status":"ok"`, como no passo 3. Obter o certificado pode demorar um pouco; se o `curl` mostrar um erro, execute de novo um pouco mais tarde. nginx e mais detalhes: [Adicionar HTTPS](docs/SELF_HOSTING.md#4-add-https)

Depois disso, o remetente e o destinatário adicionam `--host` com o seu nome de domínio a cada comando, como nos exemplos acima. Backups, atualizações e configurações estão em [Hospedar o Secrex por conta própria](docs/SELF_HOSTING.md).

## Como funciona

```mermaid
flowchart LR
    A["Computador do remetente<br>criptografa"] -->|conteúdo criptografado| S["Servidor Secrex<br>guarda só o conteúdo criptografado"]
    S -->|uma única vez| B["Computador do destinatário<br>descriptografa"]
    A -.->|ID e senha, informados pelo remetente| B
```

1. **Criptografar.** A CLI do remetente cria uma senha aleatória e criptografa o texto e os arquivos com ela. Só o conteúdo criptografado vai para o servidor.
2. **Guardar.** A partir da senha, a CLI também calcula um segundo valor, a prova, e o envia junto. O servidor guarda apenas um hash da prova, feito com Argon2id. Com o hash, ele consegue conferir uma prova, mas não consegue calcular a prova nem a senha a partir dele. O texto criptografado fica em um banco de dados, que é criptografado mais uma vez com a chave do `.env`, e cada anexo criptografado é um arquivo separado.
3. **Entregar uma única vez.** A CLI do destinatário calcula a prova a partir da mesma senha e a envia. Se estiver correta, o servidor entrega o conteúdo criptografado a esse destinatário e, a partir daí, recusa qualquer outra pessoa. Começa então uma sessão de leitura de no máximo 5 minutos, e `Session expires at` mostra quando ela termina. Até lá, só a mesma sessão pode obter o conteúdo de novo.
4. **Descriptografar e excluir.** A CLI do destinatário descriptografa o conteúdo com a senha. Se o segredo tiver um anexo ou tiver sido enviado com um código, a CLI manda o servidor excluir imediatamente o que ele guarda. Caso contrário, o servidor o exclui quando a sessão de leitura expira. Um segredo que ninguém abre é excluído quando expira, após 7 dias, a menos que você escolha um prazo menor.

O servidor nunca recebe a senha, o texto original nem os nomes dos arquivos. Ele conhece o ID, o tamanho, as datas e horas e se o segredo foi aberto.

**Com uma chave pública** (`--to-key`), não há senha. O destinatário tem duas chaves que formam um par: o que é criptografado com a chave pública só pode ser descriptografado com a chave privada, que permanece no computador do destinatário. A CLI do remetente cria uma chave aleatória, criptografa o conteúdo com ela e criptografa essa chave aleatória com a chave pública. O servidor guarda os dois e não consegue descriptografar nenhum deles.

**Com um código** (`--to-code`), o `secrex receive --wait` do destinatário cria as duas chaves e envia a chave pública ao servidor, de onde a CLI do remetente a obtém. O código contém a impressão digital da chave pública, um valor curto calculado a partir dela. A CLI do remetente a calcula de novo e não envia nada se for diferente; por isso, o servidor não consegue trocar a chave. Consulte [Segurança e privacidade](docs/SECURITY_MODEL.md#who-provides-the-public-key).

Com uma chave pública ou um código, a prova é calculada a partir da chave aleatória. Os passos 3 e 4 são os mesmos: o servidor entrega o conteúdo uma única vez e depois o exclui.

A CLI só se conecta com TLS 1.3 e a troca de chaves híbrida pós-quântica X25519MLKEM768. O que isso protege e o que não protege: [Criptografia pós-quântica](docs/SECURITY_MODEL.md#post-quantum-cryptography)

## O serviço de código fechado secrex.scaletag.top

`secrex.scaletag.top` executa outro servidor, cujo código não está neste repositório. Ele trata o conteúdo criptografado da mesma forma, e todos os comandos `secrex` acima funcionam com ele sem `--host`. A mesma CLI também oferece os recursos extras dele, que o servidor de código aberto não tem:

- **Contas e tokens de API**, salvos em um computador com [`secrex init`](docs/CLI_GUIDE.md#set-up-a-computer) ou `secrex token set`. O site lista os segredos enviados e mostra se cada um foi lido.
- **[`secrex status`](docs/CLI_GUIDE.md#check-this-computer)**, que verifica o token e a chave pública de um computador.
- **[Chaves públicas publicadas](docs/CLI_GUIDE.md#public-keys-of-an-account)**, para enviar sabendo apenas o e-mail de uma conta. As chaves vêm do servidor; com `--expect-fingerprint`, a CLI só envia se elas tiverem a impressão digital que você indicar.
- **[Chaves públicas de pessoas sem conta](docs/CLI_GUIDE.md#deliver-a-public-key-without-an-account)**, que o dono de uma conta confirma no site.
- **[A receber](docs/CLI_GUIDE.md#inbox)**, a lista dos segredos não lidos que foram enviados a uma conta.
- **[E-mail](docs/CLI_GUIDE.md#send-by-email)** para o destinatário com o ID, sem a senha.
- **[Chaves predefinidas](docs/CLI_GUIDE.md#use-a-preset-key)**, para usar uma mesma chave combinada em vários segredos.
- **Site em 9 idiomas**, com autenticação em dois fatores opcional para entrar e para alterar as chaves públicas de uma conta.

Como se cadastrar e usar esses recursos: <https://secrex.scaletag.top/help>

## Mais

As páginas abaixo estão em inglês. Os documentos em `docs/` também têm uma versão em chinês.

- [Enviar arquivos](docs/CLI_GUIDE.md#send-files) · [Enviar com um código](docs/CLI_GUIDE.md#send-with-a-code) · [Chaves públicas](docs/CLI_GUIDE.md#public-keys) · [Revogar um segredo](docs/CLI_GUIDE.md#cancel-a-secret) · [Usar na CI](docs/CI.md) · [Todas as opções](docs/CLI_GUIDE.md)
- [Problemas comuns](docs/TROUBLESHOOTING.md) · [Segurança e privacidade](docs/SECURITY_MODEL.md)
- [Desenvolvimento](docs/DEVELOPMENT.md) · [Referência da CLI para scripts](cli/README.md)

Licença: [MIT](LICENSE), para a CLI e o servidor de código aberto deste repositório.

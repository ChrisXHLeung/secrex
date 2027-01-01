# Secrex

[English](README.md) · [中文](README.zh-CN.md) · 日本語 · [한국어](README.ko.md) · [Français](README.fr.md) · [Português](README.pt.md) · [Español](README.es.md) · [Deutsch](README.de.md) · [Italiano](README.it.md)

パスワード、メモ、小さなファイルやフォルダーを、一度しか開けない形で送れます。内容はあなたのパソコンで暗号化されてからアップロードされ、サーバーが保存するのは暗号化された内容だけです。

このリポジトリには、オープンソースのプログラムが 2 つあります（[MIT](LICENSE)）。

- **CLI**（[`cli/`](cli/)）：ターミナルで使うコマンド `secrex` です。送信者はこれで内容を暗号化して送り、受信者はこれで開いて復号します。
- **サーバー**（[`server/`](server/)）：自分の Linux サーバーで動かすプログラムです。単一ファイルとして、または Docker コンテナで動かします。暗号化された内容を保存し、一度だけ渡して、削除します。アカウント、メール、Web ページ、管理画面はありません。

**CLI は、何も指定しなければ `secrex.scaletag.top` に接続します。自分のサーバーは `--host` で指定します。** `secrex.scaletag.top` はクローズドソースのサービスで、[追加機能](#クローズドソースのサービス-secrexscaletagtop)があります。以下の例では自分のサーバーを使い、ドメイン名は `secrex.example.com` とします。用意する方法は[自分のサーバーを動かす](#自分のサーバーを動かす)にあります。

## インストール

送信者も受信者も、次のコマンドを実行します。このリポジトリの CLI がインストールされます。その後は [`secrex --update`](docs/CLI_GUIDE.md#update-and-uninstall) で最新のリリースに更新できます。

```sh
curl -fsSL https://secrex.scaletag.top/cli/install.sh | bash
```

Windows（x64）では Git Bash または WSL で、Linux（x64）と Apple シリコン搭載の Mac ではターミナルで実行します。最後の行が `Open a new terminal` で始まる場合は、新しいターミナルを開いてください。`secrex version` でインストール済みのバージョンを確認できます。[インストールの詳細](docs/CLI_GUIDE.md#install)

## コードで送る

2 人で一緒に問題を調べていて、一方が相手の持つパスワードを必要としています。受信者は次のコマンドを実行し、そのまま待ちます。

```sh
secrex receive --wait --host secrex.example.com
```

コード（`Code`）が表示されます。

```text
Code: ABCD-EFGH-2345.0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
It works for one secret, until 2030-01-01T09:15:00Z. The sender runs:

  secrex send --to-code ABCD-EFGH-2345.0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef --host secrex.example.com

Waiting for the secret. Press Ctrl+C to stop.
```

受信者はコードを送信者に伝え、送信者は表示されたコマンドを実行します。

```sh
secrex send --to-code ABCD-EFGH-2345.0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef --host secrex.example.com
```

送信者がテキストを入力すると、数秒後に受信者のターミナルに表示されます。パスワードや ID を伝える必要はありません。コードの有効期間は 15 分で、`--expires 1h` を付けると 1 時間になります。ファイルやフォルダーを送るには `--attach certificates` を付けます。詳細：[コードで送る](docs/CLI_GUIDE.md#send-with-a-code)

## メニューを使う

ターミナルで `secrex -it` を実行すると、必要なことを順に尋ねてきます。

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

たとえばパスワードでテキストを送る場合は、`1`（Send、送信）を選び、次の 3 つの手順を進めます。

1. **How will they open it?（相手はどうやって開きますか）** `1`（Give them a password、パスワードを伝える）を選びます。Secrex がランダムなパスワードを作ります。
2. **What do you send?（何を送りますか）** `1` を選び、テキストを入力して、Ctrl+D を 2 回押します。
3. **Check and confirm（確認）** `y` を入力すると送信されます。`o` を入力すると、有効期限などのオプションを変更できます。

送信後、ID、パスワード（一度だけ）、受信者が実行するコマンドが表示されます。

Esc を押すと、入力中でも前の画面に戻ります。Backspace は 1 文字を削除します。番号付きの一覧では、`b` でも戻れます。

[クローズドソースのサービス](#クローズドソースのサービス-secrexscaletagtop)の API トークンがあると、メニューでできることが増えます。詳細：[メニューを使う](docs/CLI_GUIDE.md#use-the-menu)

## 例：CI から証明書を送る

CI のジョブが Let's Encrypt で証明書を作成し、フォルダー `certificates` に保存しました。ジョブはこのフォルダーを送ります。

```sh
secrex send --attach certificates --host secrex.example.com --json > secrex.json
```

`secrex.json` には ID（`id`）と、新しいランダムなパスワード（`password`）が入ります。受信者には両方が必要です。人が受け取る場合は、次のコマンドを実行してパスワードを入力します。

```sh
secrex receive EXAMPLE-ID-NOT-REAL-0A --host secrex.example.com
```

CI のジョブでも受け取れます。ID は変数 `SECREX_ID` に、パスワードは `SECREX_KEY` に入れます。CLI は `SECREX_KEY` を自動的に読み取ります。

```sh
secrex receive "$SECREX_ID" --host secrex.example.com --attachments-dir received
```

ファイルは `received/certificates` に保存されます。両方のジョブの完全なワークフロー：[CI で Secrex を使う](docs/CI.md)

## 手動で送る、開く

アカウントは必要ありません。次を実行します。

```sh
secrex send --host secrex.example.com
```

テキストを入力するか貼り付けて、Ctrl+D を 2 回押します。Enter を押した直後で、カーソルが新しい行にある場合は 1 回で送信されます。

```text
Type or paste the text, then press Ctrl+D to send (twice if not on a new line) or Ctrl+C to cancel.
Guest Wi-Fi password: example-only-1234
Share URL:   https://secrex.example.com/secrex/EXAMPLE-ID-NOT-REAL-0A
Expires at:  2030-01-01T10:00:00Z
Password:    EXAMPLE-PASSWORD-NOT-REAL-00000000000000000
Revoke code: EXAMPLE-ID-NOT-REAL-0A.EXAMPLE-REVOKE-CODE-NOT-REAL-00000000000000
Secret ID:   EXAMPLE-ID-NOT-REAL-0A
```

受信者に必要なのは `Secret ID` と `Password` です。`Share URL` には ID が含まれていて、`secrex receive` では ID の代わりに使えます。これは Web ページではありません。自分のサーバーの場合、ブラウザーで開いても `{"error":"Endpoint not found."}` としか表示されません。これらの行の下には、受信者が実行するコマンドも表示されます。

```sh
secrex receive EXAMPLE-ID-NOT-REAL-0A --host secrex.example.com
```

受信者は、パスワードを取り出しキー（extraction key）として入力します。入力した文字は画面に表示されません。その後、テキストが表示されます。

```text
Extraction key or password (input is hidden):
Guest Wi-Fi password: example-only-1234
Decrypted secret (text: 39 bytes, attachments: 0, saved: 0). Session expires at 2030-01-01T09:20:00Z.
```

シークレット（送った内容）を開けるのは一度だけです。テキストは表示されるだけで、保存されません。パスワードを打ち間違えても、シークレットは使用済みになりません。添付されたファイルやフォルダーは、`secrex-20300101-091500` のように日時を名前にした新しいフォルダーに保存されます。タイトルも同じ場所に保存されます。タイトルは 120 文字以内の短いテキストで、送信者が `--title-file title.txt` を使ってファイルから付けられます。

テキストを入力する代わりにファイルやフォルダーを送るには、送信者が `--attach` を付けます。

```sh
secrex send --attach certificates --host secrex.example.com
```

## 公開鍵で送る（パスワード不要）

受信者は、最初に一度だけ鍵ペアを作ります。

```sh
secrex keygen
```

```text
Private key: saved to /home/sam/.config/secrex/identity.txt (0600)
Public key:
age1pq1EXAMPLE-PUBLIC-KEY-NOT-REAL
```

実際の公開鍵は、約 2,000 文字の 1 行のテキストです。受信者はこれを、たとえばファイルに入れて送信者に渡します。送信者は、公開鍵そのもの、またはファイルのパスを指定します。ここではファイル `partner.pub` を使い、フォルダー `certificates` を送ります。

```sh
secrex send --to-key partner.pub --attach certificates --host secrex.example.com
```

出力にはパスワードの代わりに `Public keys:` の行があります。受信者に必要なのは ID だけです。次のコマンドを実行すると、秘密鍵は自動的に見つかります。

```sh
secrex receive EXAMPLE-ID-NOT-REAL-0A --host secrex.example.com
```

`secrex keygen` が作るのは、耐量子ハイブリッド鍵（ML-KEM-768 と X25519）です。Secrex が暗号化できるのは、この種類の鍵に対してだけです。詳細：[公開鍵](docs/CLI_GUIDE.md#public-keys)

## シークレットを取り消す

送信者が間違ったフォルダーを添付しましたが、シークレットはまだ誰にも開かれていません。送信者は、`secrex send` の出力にある取り消しコードをファイル `revoke.txt` に保存します。`Revoke code:` という文字は含めず、コードだけを保存します。その後、次を実行します。

```sh
secrex revoke --revoke-file revoke.txt --host secrex.example.com
```

`Unopened secret revoked.` と表示され、シークレットは開けなくなります。すでに開かれたシークレットは取り消せません。詳細：[シークレットを取り消す](docs/CLI_GUIDE.md#cancel-a-secret)

## 自分のサーバーを動かす

自分のサーバーがあれば、テキスト（12,000 バイトまで）とファイル（圧縮後 5 MiB まで）を、パスワード、公開鍵、コードのいずれかで送れます。有効期間（15 分、1 時間、1 日、7 日）を選ぶことも、シークレットを取り消すこともできます。サーバーに接続できる人は誰でも使えます。

必要なのは、x64 または ARM64 のプロセッサーを搭載した Linux サーバーと、そのサーバーを指すドメイン名です。ポート 80 と 443 を開けておきます。コマンドでは `curl` と `openssl` を使います。`secrex.example.com` は自分のドメイン名に置き換えてください。

### 1. 設定を作る

あなたのアドレスと、データベース用の新しいランダムな鍵を書いたファイル `.env` を作ります。どちらの動かし方でも、このファイルを使います。

```sh
(umask 077; printf 'PUBLIC_ORIGIN=https://secrex.example.com\nDB_ENCRYPTION_KEY=%s\n' "$(openssl rand -hex 32)" > .env)
```

### 2. サーバーを起動する

どちらかの方法を選び、`.env` があるフォルダーでコマンドを実行します。

**単一ファイルで動かす。** プログラムをダウンロードし、実行できるようにして起動します。次のコマンドは x64 用で、この場合 `uname -m` は `x86_64` と表示します。`aarch64` と表示される場合は ARM64 なので、アドレスの末尾を `secrex-server-linux-arm64` にしてください。

```sh
curl -fL -o secrex-server https://github.com/ChrisXHLeung/secrex/releases/latest/download/secrex-server-linux-amd64
chmod +x secrex-server
./secrex-server --env-file .env
```

`Secrex server listening on 127.0.0.1:9999` と表示され、Ctrl+C を押すまでこのターミナルで動きます。ターミナルを閉じたときにも停止することがあります。バックグラウンドで動かし続け、コンピューターと一緒に起動させるには、[サービスとして動かします](docs/SELF_HOSTING.md#run-the-single-file-as-a-service)。データはフォルダー `data` に保存されます。

**コンテナで動かす。** Docker と Git が必要です。まずイメージをビルドします。初回は数分かかります。

```sh
git clone https://github.com/ChrisXHLeung/secrex.git
docker build -t secrex ./secrex
```

次にコンテナを起動します。バックグラウンドで動き、データはボリューム `secrex-server-data` に保存されます。

```sh
docker run -d --name secrex --restart unless-stopped \
  --publish 127.0.0.1:9999:9999 \
  --env-file .env \
  --volume secrex-server-data:/var/lib/secrex/data \
  --read-only --tmpfs /tmp:rw,noexec,nosuid,size=64m \
  --cap-drop=ALL --security-opt=no-new-privileges:true \
  secrex
```

### 3. 動作を確認する

サーバー上で次を実行します。単一ファイルで動かしている場合は、別のターミナルで実行してください。

```sh
curl http://127.0.0.1:9999/readyz
```

応答に `"status":"ok"` が含まれます。

### 4. HTTPS を設定する

CLI は HTTPS でしか接続しないため、この手順は必須です。Caddy は、あなたのドメイン名への HTTPS 接続を受け付けて、ポート 9999 に渡すプログラムです。HTTPS に必要な証明書は Caddy が自動的に取得します。

お使いのシステム用のパッケージで、[Caddy](https://caddyserver.com/docs/install) 2.10.0 以降をインストールします。`caddy version` でバージョンを確認できます。Debian と Ubuntu 以外のシステムでは、`sudo systemctl enable --now caddy` で起動します。パッケージに付属するファイル `/etc/caddy/Caddyfile` には、サンプルの Web サイトが書かれています。全体を次の 3 行に置き換えてください。すでに Caddy で自分の Web サイトを公開している場合は、置き換えずに、この 3 行をファイルの末尾に追加します。

```caddyfile
secrex.example.com {
    reverse_proxy 127.0.0.1:9999
}
```

Caddy にファイルを読み込み直させます。

```sh
sudo systemctl reload caddy
```

ドメイン名でサーバーを確認します。

```sh
curl https://secrex.example.com/readyz
```

手順 3 と同じように、応答に `"status":"ok"` が含まれます。証明書の取得に少し時間がかかることがあります。`curl` がエラーを表示した場合は、しばらくしてからもう一度実行してください。nginx の設定と詳細：[HTTPS を設定する](docs/SELF_HOSTING.md#4-add-https)

その後は、上の例と同じように、送信者も受信者もすべてのコマンドに `--host` と自分のドメイン名を付けます。バックアップ、更新、設定については、[Secrex を自分で動かす](docs/SELF_HOSTING.md)を参照してください。

## 仕組み

```mermaid
flowchart LR
    A["送信者のパソコン<br>暗号化"] -->|暗号化された内容| S["Secrex サーバー<br>暗号化された内容だけを保存"]
    S -->|一度だけ| B["受信者のパソコン<br>復号"]
    A -.->|ID とパスワードは送信者が伝える| B
```

1. **暗号化する。** 送信者の CLI がランダムなパスワードを作り、それでテキストとファイルを暗号化します。サーバーに送られるのは暗号化された内容だけです。
2. **保存する。** CLI はパスワードからもう 1 つの値（証明値）も計算し、一緒に送ります。サーバーは、証明値から Argon2id で計算したハッシュだけを保存します。ハッシュがあれば、サーバーは証明値が正しいかどうかを確認できますが、ハッシュから証明値やパスワードを求めることはできません。暗号化されたテキストはデータベースに入り、データベースは `.env` の鍵でさらに暗号化されます。暗号化された添付ファイルは、それぞれ別のファイルになります。
3. **一度だけ渡す。** 受信者の CLI は、同じパスワードから証明値を計算して送ります。正しければ、サーバーは暗号化された内容をこの受信者に渡し、それ以降はほかの誰にも渡しません。ここから最長 5 分間の閲覧セッションが始まり、`Session expires at` にその終了時刻が表示されます。それまでの間、内容をもう一度取得できるのは同じセッションだけです。
4. **復号して削除する。** 受信者の CLI がパスワードで内容を復号します。添付ファイルがある場合や、コードで送られた場合は、CLI がサーバーに、保存している内容をすぐに削除させます。それ以外の場合は、閲覧セッションが終わるとサーバーが削除します。誰も開かなかったシークレットは、期限が切れると削除されます。期限は 7 日で、もっと短くすることもできます。

サーバーがパスワード、元のテキスト、ファイル名を受け取ることはありません。サーバーにわかるのは、ID、サイズ、日時、シークレットが開かれたかどうかです。

**公開鍵を使う場合**（`--to-key`）、パスワードはありません。受信者は対になる 2 つの鍵を持っています。公開鍵で暗号化したものは秘密鍵でしか復号できず、秘密鍵は受信者のパソコンから出ません。送信者の CLI はランダムな鍵を作って内容を暗号化し、そのランダムな鍵を公開鍵で暗号化します。サーバーは両方を保存しますが、どちらも復号できません。

**コードを使う場合**（`--to-code`）、受信者の `secrex receive --wait` が 2 つの鍵を作り、公開鍵をサーバーに送ります。送信者の CLI は、それをサーバーから受け取ります。コードには公開鍵のフィンガープリント、つまり公開鍵から計算した短い値が含まれています。送信者の CLI はこれを計算し直し、一致しなければ何も送りません。そのため、サーバーが公開鍵をすり替えることはできません。[セキュリティとプライバシー](docs/SECURITY_MODEL.md#who-provides-the-public-key)を参照してください。

公開鍵やコードを使う場合、証明値はランダムな鍵から計算されます。手順 3 と 4 は同じです。サーバーは内容を一度だけ渡し、その後削除します。

CLI の接続に使われるのは、TLS 1.3 と耐量子ハイブリッド鍵交換 X25519MLKEM768 だけです。これで保護されるものとされないもの：[耐量子暗号](docs/SECURITY_MODEL.md#post-quantum-cryptography)

## クローズドソースのサービス secrex.scaletag.top

`secrex.scaletag.top` では別のサーバーが動いていて、そのコードはこのリポジトリにはありません。暗号化された内容の扱い方は同じで、上の `secrex` コマンドはすべて `--host` なしで使えます。同じ CLI で、オープンソースのサーバーにはない次の追加機能も使えます。

- **アカウントと API トークン**：[`secrex init`](docs/CLI_GUIDE.md#set-up-a-computer) または `secrex token set` でパソコンに保存します。Web サイトには、送信したシークレットと、それぞれが読まれたかどうかが一覧表示されます。
- **[`secrex status`](docs/CLI_GUIDE.md#check-this-computer)**：パソコンにあるトークンと公開鍵を確認します。
- **[アカウントで公開した公開鍵](docs/CLI_GUIDE.md#public-keys-of-an-account)**：アカウントのメールアドレスだけで送れます。公開鍵はサーバーから届きます。`--expect-fingerprint` を付けると、指定したフィンガープリントと一致する場合にだけ送信します。
- **[アカウントのない人から届く公開鍵](docs/CLI_GUIDE.md#deliver-a-public-key-without-an-account)**：アカウントの持ち主が Web サイトで確認して承認します。
- **[受信待ち](docs/CLI_GUIDE.md#inbox)**：アカウント宛ての未読シークレットの一覧です。
- **[メール](docs/CLI_GUIDE.md#send-by-email)**：受信者に ID をメールで送ります。パスワードは含まれません。
- **[事前共有キー](docs/CLI_GUIDE.md#use-a-preset-key)**：一度決めたキーを、多くのシークレットに使えます。
- **9 言語の Web サイト**：サインインと、アカウントの公開鍵の変更に、2 要素認証を設定できます。

登録と使い方：<https://secrex.scaletag.top/help>

## その他の情報

以下のリンク先のページは英語です。`docs/` の文書には中国語版もあります。

- [ファイルを送る](docs/CLI_GUIDE.md#send-files) · [コードで送る](docs/CLI_GUIDE.md#send-with-a-code) · [公開鍵](docs/CLI_GUIDE.md#public-keys) · [シークレットを取り消す](docs/CLI_GUIDE.md#cancel-a-secret) · [CI で使う](docs/CI.md) · [すべてのオプション](docs/CLI_GUIDE.md)
- [よくある問題](docs/TROUBLESHOOTING.md) · [セキュリティとプライバシー](docs/SECURITY_MODEL.md)
- [開発](docs/DEVELOPMENT.md) · [スクリプト向け CLI リファレンス](cli/README.md)

ライセンス：[MIT](LICENSE)。このリポジトリの CLI とオープンソースのサーバーに適用されます。

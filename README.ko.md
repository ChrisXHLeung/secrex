# Secrex

[English](README.md) · [中文](README.zh-CN.md) · [日本語](README.ja.md) · 한국어 · [Français](README.fr.md) · [Português](README.pt.md) · [Español](README.es.md) · [Deutsch](README.de.md) · [Italiano](README.it.md)

비밀번호, 메모, 작은 파일이나 폴더를 한 번만 열 수 있게 보냅니다. 내용은 내 컴퓨터에서 암호화된 뒤 업로드되며, 서버는 암호화된 내용만 저장합니다.

이 저장소에는 오픈 소스 프로그램이 두 개 있습니다([MIT](LICENSE)).

- **CLI**([`cli/`](cli/)): 터미널에서 쓰는 명령 `secrex`입니다. 보내는 사람은 이것으로 내용을 암호화해 보내고, 받는 사람은 이것으로 열어 복호화합니다.
- **서버**([`server/`](server/)): 내 Linux 서버에서 실행하는 프로그램입니다. 단일 파일이나 Docker 컨테이너로 실행합니다. 암호화된 내용을 저장하고, 한 번만 전달한 뒤 삭제합니다. 계정, 이메일, 웹페이지, 관리 화면은 없습니다.

**CLI는 기본적으로 `secrex.scaletag.top`에 연결합니다. 내 서버는 `--host`로 지정합니다.** `secrex.scaletag.top`은 [추가 기능](#비공개-소스-서비스-secrexscaletagtop)이 있는 비공개 소스 서비스입니다. 아래 예시는 내 서버를 사용하며, 도메인 이름은 `secrex.example.com`입니다. 설치 방법은 [내 서버 실행하기](#내-서버-실행하기)에 있습니다.

## 설치

보내는 사람과 받는 사람 모두 다음 명령을 실행합니다. 이 저장소의 CLI가 설치됩니다. 나중에는 [`secrex --update`](docs/CLI_GUIDE.md#update-and-uninstall)로 최신 릴리스로 업데이트합니다.

```sh
curl -fsSL https://secrex.scaletag.top/cli/install.sh | bash
```

Windows(x64)에서는 Git Bash나 WSL에서, Linux(x64)와 Apple Silicon Mac에서는 터미널에서 실행합니다. 마지막 줄이 `Open a new terminal`로 시작하면 새 터미널을 여세요. `secrex version`은 설치된 버전을 표시합니다. [설치에 관한 자세한 내용](docs/CLI_GUIDE.md#install)

## 코드로 보내기

두 사람이 함께 문제를 해결하는 중이고, 한 사람이 상대방이 가진 비밀번호를 받아야 합니다. 받는 사람은 다음 명령을 실행하고 그대로 둡니다.

```sh
secrex receive --wait --host secrex.example.com
```

코드(`Code`)가 표시됩니다.

```text
Code: ABCD-EFGH-2345.0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
It works for one secret, until 2030-01-01T09:15:00Z. The sender runs:

  secrex send --to-code ABCD-EFGH-2345.0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef --host secrex.example.com

Waiting for the secret. Press Ctrl+C to stop.
```

받는 사람이 코드를 보내는 사람에게 알려 주고, 보내는 사람은 표시된 명령을 실행합니다.

```sh
secrex send --to-code ABCD-EFGH-2345.0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef --host secrex.example.com
```

보내는 사람이 텍스트를 입력하면 몇 초 뒤 받는 사람의 터미널에 나타납니다. 비밀번호나 ID를 알려 줄 필요가 없습니다. 코드는 15분 동안 유효하며, `--expires 1h`를 추가하면 1시간입니다. 파일이나 폴더를 보내려면 `--attach certificates`를 추가합니다. 자세한 내용: [코드로 보내기](docs/CLI_GUIDE.md#send-with-a-code)

## 메뉴 사용하기

터미널에서 `secrex -it`를 실행하면 필요한 것을 하나씩 묻습니다.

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

예를 들어 텍스트를 비밀번호로 보내려면 `1`(Send, 보내기)을 선택하고 다음 3단계를 진행합니다.

1. **How will they open it? (상대방이 어떻게 여나요?)** `1`(Give them a password, 비밀번호 알려 주기)을 선택합니다. Secrex가 무작위 비밀번호를 만듭니다.
2. **What do you send? (무엇을 보내나요?)** `1`을 선택하고 텍스트를 입력한 뒤 Ctrl+D를 두 번 누릅니다.
3. **Check and confirm (확인)** `y`를 입력하면 보냅니다. `o`를 입력하면 만료 시간 같은 옵션을 바꿀 수 있습니다.

보낸 뒤에는 ID, 비밀번호(한 번만), 받는 사람이 실행할 명령이 표시됩니다.

Esc를 누르면 입력 중에도 이전 화면으로 돌아갑니다. Backspace는 글자 하나를 지웁니다. 번호가 있는 목록에서는 `b`로도 돌아갈 수 있습니다.

[비공개 소스 서비스](#비공개-소스-서비스-secrexscaletagtop)의 API 토큰이 있으면 메뉴에서 더 많은 일을 할 수 있습니다. 자세한 내용: [메뉴 사용하기](docs/CLI_GUIDE.md#use-the-menu)

## 예: CI에서 인증서 보내기

CI 작업이 Let's Encrypt로 인증서를 만들어 `certificates` 폴더에 넣었습니다. 이제 이 폴더를 보냅니다.

```sh
secrex send --attach certificates --host secrex.example.com --json > secrex.json
```

`secrex.json`에는 ID(`id`)와 새로 만든 무작위 비밀번호(`password`)가 들어 있습니다. 받는 사람에게 둘 다 필요합니다. 사람이 받는 경우에는 다음 명령을 실행하고 비밀번호를 입력합니다.

```sh
secrex receive EXAMPLE-ID-NOT-REAL-0A --host secrex.example.com
```

CI 작업도 받을 수 있습니다. ID는 변수 `SECREX_ID`에, 비밀번호는 `SECREX_KEY`에 넣습니다. CLI는 `SECREX_KEY`를 자동으로 읽습니다.

```sh
secrex receive "$SECREX_ID" --host secrex.example.com --attachments-dir received
```

파일은 `received/certificates`에 저장됩니다. 두 작업의 전체 워크플로: [CI에서 Secrex 사용하기](docs/CI.md)

## 직접 보내고 열기

계정은 필요 없습니다. 다음을 실행합니다.

```sh
secrex send --host secrex.example.com
```

텍스트를 입력하거나 붙여넣은 뒤 Ctrl+D를 두 번 누릅니다. 방금 Enter를 눌러 커서가 새 줄에 있으면 한 번만 눌러도 됩니다.

```text
Type or paste the text, then press Ctrl+D to send (twice if not on a new line) or Ctrl+C to cancel.
Guest Wi-Fi password: example-only-1234
Share URL:   https://secrex.example.com/secrex/EXAMPLE-ID-NOT-REAL-0A
Expires at:  2030-01-01T10:00:00Z
Password:    EXAMPLE-PASSWORD-NOT-REAL-00000000000000000
Revoke code: EXAMPLE-ID-NOT-REAL-0A.EXAMPLE-REVOKE-CODE-NOT-REAL-00000000000000
Secret ID:   EXAMPLE-ID-NOT-REAL-0A
```

받는 사람에게는 `Secret ID`와 `Password`가 필요합니다. `Share URL`에는 ID가 들어 있으며, `secrex receive`에서 ID 대신 쓸 수 있습니다. 이것은 웹페이지가 아닙니다. 내 서버에서는 브라우저로 열어도 `{"error":"Endpoint not found."}`만 표시됩니다. 이 줄들 아래에는 받는 사람이 실행할 명령도 표시됩니다.

```sh
secrex receive EXAMPLE-ID-NOT-REAL-0A --host secrex.example.com
```

받는 사람은 비밀번호를 추출 키(extraction key)로 입력합니다. 입력한 내용은 화면에 보이지 않습니다. 그러면 텍스트가 표시됩니다.

```text
Extraction key or password (input is hidden):
Guest Wi-Fi password: example-only-1234
Decrypted secret (text: 39 bytes, attachments: 0, saved: 0). Session expires at 2030-01-01T09:20:00Z.
```

비밀 메시지(보낸 내용)는 한 번만 열 수 있습니다. 텍스트는 화면에 표시될 뿐 저장되지 않습니다. 비밀번호를 잘못 입력해도 비밀 메시지를 여는 기회는 사라지지 않습니다. 첨부된 파일이나 폴더는 `secrex-20300101-091500`처럼 날짜와 시간으로 이름 붙인 새 폴더에 저장됩니다. 제목도 같은 곳에 저장됩니다. 제목은 최대 120자의 짧은 텍스트이며, 보내는 사람이 `--title-file title.txt`로 파일에서 읽어 추가할 수 있습니다.

텍스트를 입력하는 대신 파일이나 폴더를 보내려면 보내는 사람이 `--attach`를 추가합니다.

```sh
secrex send --attach certificates --host secrex.example.com
```

## 비밀번호 없이 공개 키로 보내기

받는 사람은 처음 한 번만 키 쌍을 만듭니다.

```sh
secrex keygen
```

```text
Private key: saved to /home/sam/.config/secrex/identity.txt (0600)
Public key:
age1pq1EXAMPLE-PUBLIC-KEY-NOT-REAL
```

실제 공개 키는 약 2,000자로 된 한 줄의 텍스트입니다. 받는 사람은 이것을 파일 등에 담아 보내는 사람에게 전달합니다. 보내는 사람은 공개 키 자체나 파일 경로를 지정합니다. 여기서는 `partner.pub` 파일을 사용해 `certificates` 폴더를 보냅니다.

```sh
secrex send --to-key partner.pub --attach certificates --host secrex.example.com
```

출력에는 비밀번호 대신 `Public keys:` 줄이 있습니다. 받는 사람에게는 ID만 있으면 됩니다. 다음 명령을 실행하면 개인 키를 자동으로 찾습니다.

```sh
secrex receive EXAMPLE-ID-NOT-REAL-0A --host secrex.example.com
```

`secrex keygen`은 양자 내성 하이브리드 키(ML-KEM-768과 X25519)를 만듭니다. Secrex는 이 종류의 키로만 암호화합니다. 자세한 내용: [공개 키](docs/CLI_GUIDE.md#public-keys)

## 비밀 메시지 취소하기

보내는 사람이 잘못된 폴더를 첨부했고, 아직 아무도 비밀 메시지를 열지 않았습니다. 보내는 사람은 `secrex send` 출력에 있는 취소 코드를 `revoke.txt` 파일에 저장합니다. `Revoke code:`라는 글자는 빼고 코드만 저장합니다. 그런 다음 실행합니다.

```sh
secrex revoke --revoke-file revoke.txt --host secrex.example.com
```

`Unopened secret revoked.`가 표시되고 비밀 메시지를 더 이상 열 수 없습니다. 이미 열린 비밀 메시지는 취소할 수 없습니다. 자세한 내용: [비밀 메시지 취소하기](docs/CLI_GUIDE.md#cancel-a-secret)

## 내 서버 실행하기

내 서버가 있으면 텍스트(최대 12,000바이트)와 파일(압축 후 최대 5 MiB)을 비밀번호, 공개 키 또는 코드로 보낼 수 있습니다. 만료 시간(15분, 1시간, 1일, 7일)을 고를 수 있고, 비밀 메시지를 취소할 수도 있습니다. 서버에 접속할 수 있는 사람은 누구나 사용할 수 있습니다.

x64 또는 ARM64 프로세서가 있는 Linux 서버와 그 서버를 가리키는 도메인 이름이 필요하며, 80번과 443번 포트가 열려 있어야 합니다. 명령에는 `curl`과 `openssl`이 쓰입니다. `secrex.example.com`은 내 도메인 이름으로 바꾸세요.

### 1. 설정 만들기

내 주소와 데이터베이스용 새 무작위 키가 들어 있는 `.env` 파일을 만듭니다. 두 실행 방법 모두 이 파일을 사용합니다.

```sh
(umask 077; printf 'PUBLIC_ORIGIN=https://secrex.example.com\nDB_ENCRYPTION_KEY=%s\n' "$(openssl rand -hex 32)" > .env)
```

### 2. 서버 시작하기

한 가지 방법을 골라 `.env`가 있는 폴더에서 명령을 실행합니다.

**단일 파일로 실행.** 프로그램을 다운로드하고 실행할 수 있게 만든 뒤 시작합니다. 다음 명령은 x64용이며, 이때 `uname -m`은 `x86_64`를 표시합니다. `aarch64`가 표시되면 ARM64이므로 주소의 끝을 `secrex-server-linux-arm64`로 바꾸세요.

```sh
curl -fL -o secrex-server https://github.com/ChrisXHLeung/secrex/releases/latest/download/secrex-server-linux-amd64
chmod +x secrex-server
./secrex-server --env-file .env
```

`Secrex server listening on 127.0.0.1:9999`가 표시되고, Ctrl+C를 누를 때까지 이 터미널에서 실행됩니다. 터미널을 닫을 때도 멈출 수 있습니다. 백그라운드에서 계속 실행하고 컴퓨터와 함께 시작되게 하려면 [서비스로 실행하세요](docs/SELF_HOSTING.md#run-the-single-file-as-a-service). 데이터는 `data` 폴더에 있습니다.

**컨테이너로 실행.** Docker와 Git이 필요합니다. 먼저 이미지를 빌드합니다. 처음에는 몇 분 걸립니다.

```sh
git clone https://github.com/ChrisXHLeung/secrex.git
docker build -t secrex ./secrex
```

그런 다음 컨테이너를 시작합니다. 백그라운드에서 실행되며, 데이터는 볼륨 `secrex-server-data`에 있습니다.

```sh
docker run -d --name secrex --restart unless-stopped \
  --publish 127.0.0.1:9999:9999 \
  --env-file .env \
  --volume secrex-server-data:/var/lib/secrex/data \
  --read-only --tmpfs /tmp:rw,noexec,nosuid,size=64m \
  --cap-drop=ALL --security-opt=no-new-privileges:true \
  secrex
```

### 3. 확인하기

서버에서 다음을 실행합니다. 단일 파일로 실행하는 경우에는 다른 터미널을 열어 실행합니다.

```sh
curl http://127.0.0.1:9999/readyz
```

응답에 `"status":"ok"`가 들어 있습니다.

### 4. HTTPS 설정하기

CLI는 HTTPS로만 연결하므로 이 단계는 꼭 필요합니다. Caddy는 내 도메인 이름으로 들어오는 HTTPS 연결을 받아 9999번 포트로 전달하는 프로그램입니다. HTTPS에 필요한 인증서는 Caddy가 자동으로 받습니다.

시스템에 맞는 패키지로 [Caddy를 설치](https://caddyserver.com/docs/install)합니다. 2.10.0 이상이 필요하며, `caddy version`이 버전을 표시합니다. Debian과 Ubuntu가 아닌 시스템에서는 `sudo systemctl enable --now caddy`로 시작합니다. 패키지에 포함된 `/etc/caddy/Caddyfile` 파일에는 예시 웹사이트가 들어 있습니다. 전체 내용을 다음 세 줄로 바꾸세요. Caddy가 이미 내 다른 웹사이트를 제공하고 있다면 바꾸지 말고 이 세 줄을 파일 끝에 추가하세요.

```caddyfile
secrex.example.com {
    reverse_proxy 127.0.0.1:9999
}
```

Caddy가 파일을 다시 읽게 합니다.

```sh
sudo systemctl reload caddy
```

도메인 이름으로 서버를 확인합니다.

```sh
curl https://secrex.example.com/readyz
```

3단계와 마찬가지로 응답에 `"status":"ok"`가 들어 있습니다. 인증서를 받는 데 시간이 조금 걸릴 수 있으므로, `curl`이 오류를 표시하면 잠시 뒤 다시 실행하세요. nginx 설정과 자세한 내용: [HTTPS 설정하기](docs/SELF_HOSTING.md#4-add-https)

이제 보내는 사람과 받는 사람은 위의 예시처럼 모든 명령에 `--host`와 내 도메인 이름을 추가합니다. 백업, 업데이트, 설정은 [Secrex 직접 운영하기](docs/SELF_HOSTING.md)에 있습니다.

## 작동 방식

```mermaid
flowchart LR
    A["보내는 사람의 컴퓨터<br>암호화"] -->|암호화된 내용| S["Secrex 서버<br>암호화된 내용만 저장"]
    S -->|한 번만| B["받는 사람의 컴퓨터<br>복호화"]
    A -.->|ID와 비밀번호는 보내는 사람이 알려 줌| B
```

1. **암호화.** 보내는 사람의 CLI가 무작위 비밀번호를 만들고, 그것으로 텍스트와 파일을 암호화합니다. 서버로는 암호화된 내용만 전송됩니다.
2. **저장.** CLI는 비밀번호로 두 번째 값인 증명값도 계산해 함께 보냅니다. 서버는 증명값을 Argon2id로 계산한 해시만 저장합니다. 해시가 있으면 서버가 증명값이 맞는지 확인할 수 있지만, 해시에서 증명값이나 비밀번호를 알아낼 수는 없습니다. 암호화된 텍스트는 데이터베이스에 있고, 데이터베이스는 `.env`의 키로 한 번 더 암호화됩니다. 암호화된 첨부 파일은 각각 별도의 파일입니다.
3. **한 번만 전달.** 받는 사람의 CLI가 같은 비밀번호로 증명값을 계산해 보냅니다. 맞으면 서버는 암호화된 내용을 이 사람에게 전달하고, 그 뒤로는 다른 모든 사람을 거부합니다. 이때 최대 5분의 읽기 세션이 시작되며, `Session expires at`이 끝나는 시각을 표시합니다. 그때까지는 같은 세션만 내용을 다시 받을 수 있습니다.
4. **복호화와 삭제.** 받는 사람의 CLI가 비밀번호로 내용을 복호화합니다. 비밀 메시지에 첨부 파일이 있거나 코드로 보낸 경우, CLI는 서버에 저장된 내용을 즉시 삭제하도록 요청합니다. 그 밖의 경우에는 읽기 세션이 만료되면 서버가 삭제합니다. 아무도 열지 않은 비밀 메시지는 만료되면 삭제됩니다. 만료 시간은 7일이며 더 짧게 정할 수 있습니다.

서버는 비밀번호, 원래 텍스트, 파일 이름을 받지 않습니다. 서버가 아는 것은 ID, 크기, 시각, 그리고 비밀 메시지가 열렸는지 여부입니다.

**공개 키를 사용할 때**(`--to-key`)는 비밀번호가 없습니다. 받는 사람은 서로 짝을 이루는 키 두 개를 가지고 있습니다. 공개 키로 암호화한 것은 개인 키로만 복호화할 수 있으며, 개인 키는 받는 사람의 컴퓨터에만 있습니다. 보내는 사람의 CLI는 무작위 키를 만들어 내용을 암호화하고, 이 무작위 키를 공개 키로 암호화합니다. 서버는 둘 다 저장하지만 어느 것도 복호화할 수 없습니다.

**코드를 사용할 때**(`--to-code`)는 받는 사람의 `secrex receive --wait`가 두 키를 만들고 공개 키를 서버로 보냅니다. 보내는 사람의 CLI는 그 공개 키를 서버에서 받습니다. 코드에는 공개 키의 지문, 즉 공개 키로 계산한 짧은 값이 들어 있습니다. 보내는 사람의 CLI는 지문을 다시 계산하고, 다르면 아무것도 보내지 않습니다. 그래서 서버가 공개 키를 바꿔치기할 수 없습니다. [보안과 개인정보 보호](docs/SECURITY_MODEL.md#who-provides-the-public-key)를 참고하세요.

공개 키나 코드를 사용하면 증명값은 무작위 키로 계산됩니다. 3단계와 4단계는 같습니다. 서버는 내용을 한 번만 전달한 뒤 삭제합니다.

CLI는 TLS 1.3과 양자 내성 하이브리드 키 교환 X25519MLKEM768로만 연결합니다. 이것이 보호하는 것과 보호하지 않는 것: [양자 내성 암호](docs/SECURITY_MODEL.md#post-quantum-cryptography)

## 비공개 소스 서비스 secrex.scaletag.top

`secrex.scaletag.top`에서는 다른 서버가 실행되며, 그 코드는 이 저장소에 없습니다. 암호화된 내용을 다루는 방식은 같고, 위의 모든 `secrex` 명령은 `--host` 없이 그대로 쓸 수 있습니다. 같은 CLI로 오픈 소스 서버에는 없는 다음 추가 기능도 사용할 수 있습니다.

- **계정과 API 토큰**: [`secrex init`](docs/CLI_GUIDE.md#set-up-a-computer) 또는 `secrex token set`으로 컴퓨터에 저장합니다. 웹사이트에는 보낸 비밀 메시지와 각각 읽혔는지가 표시됩니다.
- **[`secrex status`](docs/CLI_GUIDE.md#check-this-computer)**: 컴퓨터에 있는 토큰과 공개 키를 확인합니다.
- **[계정에 게시한 공개 키](docs/CLI_GUIDE.md#public-keys-of-an-account)**: 계정의 이메일 주소만 알면 보낼 수 있습니다. 공개 키는 서버에서 받습니다. `--expect-fingerprint`를 사용하면 지정한 지문과 일치할 때만 CLI가 보냅니다.
- **[계정이 없는 사람이 보낸 공개 키](docs/CLI_GUIDE.md#deliver-a-public-key-without-an-account)**: 계정 주인이 웹사이트에서 확인합니다.
- **[받을 항목](docs/CLI_GUIDE.md#inbox)**: 계정으로 온 읽지 않은 비밀 메시지 목록입니다.
- **[이메일](docs/CLI_GUIDE.md#send-by-email)**: 받는 사람에게 ID를 이메일로 보냅니다. 비밀번호는 들어 있지 않습니다.
- **[사전 공유 키](docs/CLI_GUIDE.md#use-a-preset-key)**: 미리 정한 키 하나를 여러 비밀 메시지에 사용합니다.
- **9개 언어로 된 웹사이트**: 로그인할 때와 계정의 공개 키를 바꿀 때 2단계 인증을 사용하도록 설정할 수 있습니다.

가입 및 사용 방법: <https://secrex.scaletag.top/help>

## 더 보기

아래에 링크된 페이지는 영어입니다. `docs/`의 문서는 중국어로도 볼 수 있습니다.

- [파일 보내기](docs/CLI_GUIDE.md#send-files) · [코드로 보내기](docs/CLI_GUIDE.md#send-with-a-code) · [공개 키](docs/CLI_GUIDE.md#public-keys) · [비밀 메시지 취소하기](docs/CLI_GUIDE.md#cancel-a-secret) · [CI에서 사용하기](docs/CI.md) · [모든 옵션](docs/CLI_GUIDE.md)
- [자주 생기는 문제](docs/TROUBLESHOOTING.md) · [보안과 개인정보 보호](docs/SECURITY_MODEL.md)
- [개발](docs/DEVELOPMENT.md) · [스크립트용 CLI 참고 문서](cli/README.md)

라이선스: [MIT](LICENSE). 이 저장소의 CLI와 오픈 소스 서버에 적용됩니다.

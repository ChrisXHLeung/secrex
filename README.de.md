# Secrex

[English](README.md) · [中文](README.zh-CN.md) · [日本語](README.ja.md) · [한국어](README.ko.md) · [Français](README.fr.md) · [Português](README.pt.md) · [Español](README.es.md) · Deutsch · [Italiano](README.it.md)

Sende ein Passwort, eine Notiz oder eine kleine Datei oder einen kleinen Ordner so, dass der Inhalt nur einmal geöffnet werden kann. Alles wird vor dem Hochladen auf deinem Computer verschlüsselt, und der Server speichert nur den verschlüsselten Inhalt.

Dieses Repository enthält zwei Open-Source-Programme ([MIT](LICENSE)):

- **CLI** ([`cli/`](cli/)): der Befehl `secrex` für das Terminal. Der Absender verschlüsselt und sendet damit den Inhalt, und der Empfänger öffnet und entschlüsselt ihn damit.
- **Server** ([`server/`](server/)): ein Programm, das du auf deinem eigenen Linux-Server betreibst, als einzelne Datei oder in einem Docker-Container. Es speichert den verschlüsselten Inhalt, gibt ihn einmal heraus und löscht ihn. Es hat keine Konten, keine E-Mails, keine Webseiten und keine Verwaltungsoberfläche.

**Die CLI verbindet sich standardmäßig mit `secrex.scaletag.top`. Mit `--host` gibst du deinen eigenen Server an.** `secrex.scaletag.top` ist ein Closed-Source-Dienst mit [zusätzlichen Funktionen](#der-closed-source-dienst-secrexscaletagtop). Die folgenden Beispiele verwenden deinen eigenen Server mit dem Domainnamen `secrex.example.com`: [Eigenen Server betreiben](#eigenen-server-betreiben).

## Installation

Absender und Empfänger führen beide diesen Befehl aus. Er installiert die CLI aus diesem Repository. Später ersetzt [`secrex --update`](docs/CLI_GUIDE.md#update-and-uninstall) sie durch die neueste Version.

```sh
curl -fsSL https://secrex.scaletag.top/cli/install.sh | bash
```

Führe ihn unter Windows (x64) in Git Bash oder WSL aus, unter Linux (x64) und auf einem Mac mit Apple-Chip im Terminal. Wenn die letzte Zeile mit `Open a new terminal` beginnt, öffne danach ein neues Terminal. `secrex version` zeigt die installierte Version. [Mehr zur Installation](docs/CLI_GUIDE.md#install)

## Mit einem Code senden

Zwei Personen suchen gemeinsam nach einem Fehler, und eine braucht ein Passwort von der anderen. Der Empfänger führt diesen Befehl aus und lässt ihn laufen:

```sh
secrex receive --wait --host secrex.example.com
```

Er zeigt einen Code (`Code`):

```text
Code: ABCD-EFGH-2345.0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
It works for one secret, until 2030-01-01T09:15:00Z. The sender runs:

  secrex send --to-code ABCD-EFGH-2345.0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef --host secrex.example.com

Waiting for the secret. Press Ctrl+C to stop.
```

Der Empfänger gibt den Code dem Absender, und dieser führt den angezeigten Befehl aus:

```sh
secrex send --to-code ABCD-EFGH-2345.0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef --host secrex.example.com
```

Der Absender gibt den Text ein, und wenige Sekunden später erscheint er im Terminal des Empfängers. Weder ein Passwort noch eine ID muss weitergegeben werden. Der Code gilt 15 Minuten, mit `--expires 1h` 1 Stunde. Um eine Datei oder einen Ordner zu senden, ergänze `--attach certificates`. Einzelheiten: [Mit einem Code senden](docs/CLI_GUIDE.md#send-with-a-code)

## Ein Menü verwenden

In einem Terminal fragt `secrex -it` alles Schritt für Schritt ab:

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

Um zum Beispiel einen Text mit einem Passwort zu senden, wähle `1` (Send, senden) und gehe dann 3 Schritte durch:

1. **How will they open it? (Wie wird es geöffnet?)** Wähle `1` (Give them a password, ein Passwort geben). Secrex erzeugt ein zufälliges.
2. **What do you send? (Was sendest du?)** Wähle `1`, gib den Text ein und drücke zweimal Strg+D.
3. **Check and confirm (Prüfen und bestätigen)** Gib `y` ein, um zu senden. `o` öffnet die Optionen, zum Beispiel wann das Geheimnis abläuft.

Danach zeigt das Menü die ID, das Passwort (einmal) und den Befehl für den Empfänger.

Esc geht einen Bildschirm zurück, auch während der Eingabe. Die Rücktaste löscht ein Zeichen. In einer nummerierten Liste geht auch `b` zurück.

Mit einem API-Token für den [Closed-Source-Dienst](#der-closed-source-dienst-secrexscaletagtop) kann das Menü mehr. Einzelheiten: [Das Menü verwenden](docs/CLI_GUIDE.md#use-the-menu)

## Beispiel: ein Zertifikat aus der CI senden

Ein CI-Job hat mit Let's Encrypt ein Zertifikat im Ordner `certificates` erstellt. Er sendet den Ordner:

```sh
secrex send --attach certificates --host secrex.example.com --json > secrex.json
```

`secrex.json` enthält dann die ID (`id`) und ein neues zufälliges Passwort (`password`). Der Empfänger braucht beides. Eine Person führt diesen Befehl aus und gibt das Passwort ein:

```sh
secrex receive EXAMPLE-ID-NOT-REAL-0A --host secrex.example.com
```

Der Empfänger kann auch ein CI-Job sein, mit der ID in der Variablen `SECREX_ID` und dem Passwort in `SECREX_KEY`. Die CLI liest `SECREX_KEY` von selbst:

```sh
secrex receive "$SECREX_ID" --host secrex.example.com --attachments-dir received
```

Die Dateien liegen dann in `received/certificates`. Vollständige Workflows für beide Jobs: [Secrex in der CI verwenden](docs/CI.md)

## Von Hand senden und öffnen

Du brauchst kein Konto. Führe aus:

```sh
secrex send --host secrex.example.com
```

Gib den Text ein oder füge ihn ein und drücke dann zweimal Strg+D. Wenn du gerade die Eingabetaste gedrückt hast und in einer neuen Zeile bist, reicht einmal:

```text
Type or paste the text, then press Ctrl+D to send (twice if not on a new line) or Ctrl+C to cancel.
Guest Wi-Fi password: example-only-1234
Share URL:   https://secrex.example.com/secrex/EXAMPLE-ID-NOT-REAL-0A
Expires at:  2030-01-01T10:00:00Z
Password:    EXAMPLE-PASSWORD-NOT-REAL-00000000000000000
Revoke code: EXAMPLE-ID-NOT-REAL-0A.EXAMPLE-REVOKE-CODE-NOT-REAL-00000000000000
Secret ID:   EXAMPLE-ID-NOT-REAL-0A
```

Der Empfänger braucht die `Secret ID` und das `Password`. Die `Share URL` enthält die ID, und `secrex receive` nimmt sie anstelle der ID an. Sie ist keine Webseite: Bei deinem eigenen Server zeigt ein Browser nur `{"error":"Endpoint not found."}`. Unter diesen Zeilen zeigt Secrex auch den Befehl, den der Empfänger ausführt:

```sh
secrex receive EXAMPLE-ID-NOT-REAL-0A --host secrex.example.com
```

Der Empfänger gibt das Passwort als Extraktionsschlüssel (extraction key) ein. Die Eingabe bleibt unsichtbar. Dann sieht er den Text:

```text
Extraction key or password (input is hidden):
Guest Wi-Fi password: example-only-1234
Decrypted secret (text: 39 bytes, attachments: 0, saved: 0). Session expires at 2030-01-01T09:20:00Z.
```

Ein Geheimnis (der gesendete Inhalt) lässt sich nur einmal öffnen. Der Text wird angezeigt, aber nicht gespeichert. Ein Tippfehler im Passwort verbraucht das Geheimnis nicht. Eine angehängte Datei oder ein angehängter Ordner wird in einem neuen Ordner gespeichert, der nach Datum und Uhrzeit benannt ist, zum Beispiel `secrex-20300101-091500`. Dort wird auch der Titel gespeichert, ein kurzer Text mit bis zu 120 Zeichen, den der Absender mit `--title-file title.txt` aus einer Datei hinzufügen kann.

Um eine Datei oder einen Ordner zu senden, statt Text einzugeben, ergänzt der Absender `--attach`:

```sh
secrex send --attach certificates --host secrex.example.com
```

## An einen öffentlichen Schlüssel senden, ohne Passwort

Der Empfänger erzeugt einmal ein Schlüsselpaar:

```sh
secrex keygen
```

```text
Private key: saved to /home/sam/.config/secrex/identity.txt (0600)
Public key:
age1pq1EXAMPLE-PUBLIC-KEY-NOT-REAL
```

Der echte öffentliche Schlüssel ist eine Zeile mit etwa 2.000 Zeichen. Der Empfänger gibt ihn dem Absender, zum Beispiel in einer Datei. Der Absender verwendet den Schlüssel selbst oder den Pfad der Datei, hier `partner.pub`, und sendet den Ordner `certificates`:

```sh
secrex send --to-key partner.pub --attach certificates --host secrex.example.com
```

Die Ausgabe enthält statt eines Passworts eine Zeile `Public keys:`. Der Empfänger braucht nur die ID und führt einen Befehl aus, der den privaten Schlüssel von selbst findet:

```sh
secrex receive EXAMPLE-ID-NOT-REAL-0A --host secrex.example.com
```

Die Schlüssel von `secrex keygen` sind hybride Post-Quanten-Schlüssel (ML-KEM-768 mit X25519). Secrex verschlüsselt nur für Schlüssel dieser Art. Mehr: [Öffentliche Schlüssel](docs/CLI_GUIDE.md#public-keys)

## Ein Geheimnis widerrufen

Der Absender hat den falschen Ordner angehängt, und noch niemand hat das Geheimnis geöffnet. Der Absender speichert den Widerrufscode aus der Ausgabe von `secrex send` in der Datei `revoke.txt`, nur den Code selbst ohne die Wörter `Revoke code:`, und führt aus:

```sh
secrex revoke --revoke-file revoke.txt --host secrex.example.com
```

Secrex zeigt `Unopened secret revoked.`, und das Geheimnis lässt sich nicht mehr öffnen. Sobald es geöffnet wurde, ist das nicht mehr möglich. Einzelheiten: [Ein Geheimnis widerrufen](docs/CLI_GUIDE.md#cancel-a-secret)

## Eigenen Server betreiben

Mit deinem eigenen Server kann man Text (bis zu 12.000 Byte) und Dateien (komprimiert bis zu 5 MiB) mit einem Passwort, einem öffentlichen Schlüssel oder einem Code senden, festlegen, wann ein Geheimnis abläuft (nach 15 Minuten, 1 Stunde, 1 Tag oder 7 Tagen), und es widerrufen. Jeder, der den Server erreichen kann, kann ihn benutzen.

Du brauchst einen Linux-Server mit x64- oder ARM64-Prozessor und einen Domainnamen, der auf ihn zeigt. Die Ports 80 und 443 müssen offen sein. Die Befehle verwenden `curl` und `openssl`. Ersetze `secrex.example.com` durch deinen Domainnamen.

### 1. Konfiguration erstellen

Dieser Befehl erstellt die Datei `.env` mit deiner Adresse und einem neuen zufälligen Schlüssel für die Datenbank. Beide Arten, den Server zu betreiben, verwenden sie:

```sh
(umask 077; printf 'PUBLIC_ORIGIN=https://secrex.example.com\nDB_ENCRYPTION_KEY=%s\n' "$(openssl rand -hex 32)" > .env)
```

### 2. Server starten

Wähle eine Art und führe ihre Befehle in dem Ordner aus, der `.env` enthält.

**Als einzelne Datei.** Lade das Programm herunter, mache es ausführbar und starte es. Diese Befehle sind für x64, wo `uname -m` `x86_64` anzeigt. Für ARM64, wo es `aarch64` anzeigt, schreibe `secrex-server-linux-arm64` ans Ende der Adresse:

```sh
curl -fL -o secrex-server https://github.com/ChrisXHLeung/secrex/releases/latest/download/secrex-server-linux-amd64
chmod +x secrex-server
./secrex-server --env-file .env
```

Der Server zeigt `Secrex server listening on 127.0.0.1:9999` und läuft in diesem Terminal, bis du Strg+C drückst. Er kann auch enden, wenn du das Terminal schließt. Damit er im Hintergrund weiterläuft und zusammen mit dem Computer startet, [betreibe ihn als Dienst](docs/SELF_HOSTING.md#run-the-single-file-as-a-service). Seine Daten liegen im Ordner `data`.

**In einem Container.** Du brauchst Docker und Git. Erstelle das Image. Beim ersten Mal dauert das mehrere Minuten:

```sh
git clone https://github.com/ChrisXHLeung/secrex.git
docker build -t secrex ./secrex
```

Starte dann den Container. Er läuft im Hintergrund, und seine Daten liegen im Volume `secrex-server-data`:

```sh
docker run -d --name secrex --restart unless-stopped \
  --publish 127.0.0.1:9999:9999 \
  --env-file .env \
  --volume secrex-server-data:/var/lib/secrex/data \
  --read-only --tmpfs /tmp:rw,noexec,nosuid,size=64m \
  --cap-drop=ALL --security-opt=no-new-privileges:true \
  secrex
```

### 3. Prüfen

Führe dies auf dem Server aus, bei der einzelnen Datei in einem zweiten Terminal:

```sh
curl http://127.0.0.1:9999/readyz
```

Die Antwort enthält `"status":"ok"`.

### 4. HTTPS hinzufügen

Dieser Schritt ist notwendig, weil sich die CLI nur über HTTPS verbindet. Caddy ist ein Programm, das HTTPS-Verbindungen für deinen Domainnamen annimmt und an Port 9999 weiterleitet. Das Zertifikat für HTTPS besorgt es sich selbst.

[Installiere Caddy](https://caddyserver.com/docs/install) 2.10.0 oder neuer mit dem Paket für dein System. `caddy version` zeigt die Version. Auf anderen Systemen als Debian und Ubuntu startest du es mit `sudo systemctl enable --now caddy`. Die Datei `/etc/caddy/Caddyfile` aus dem Paket enthält eine Beispiel-Website. Ersetze ihren ganzen Inhalt durch diese drei Zeilen. Wenn Caddy bereits Websites von dir ausliefert, füge die Zeilen stattdessen am Ende hinzu:

```caddyfile
secrex.example.com {
    reverse_proxy 127.0.0.1:9999
}
```

Lass Caddy die Datei neu einlesen:

```sh
sudo systemctl reload caddy
```

Prüfe den Server mit seinem Domainnamen:

```sh
curl https://secrex.example.com/readyz
```

Die Antwort enthält `"status":"ok"`, wie in Schritt 3. Es kann einen Moment dauern, bis das Zertifikat da ist. Wenn `curl` einen Fehler zeigt, führe den Befehl etwas später noch einmal aus. nginx und weitere Einzelheiten: [HTTPS hinzufügen](docs/SELF_HOSTING.md#4-add-https)

Absender und Empfänger ergänzen dann jeden Befehl um `--host` mit deinem Domainnamen, wie in den Beispielen oben. Sicherungen, Updates und Einstellungen stehen in [Secrex selbst hosten](docs/SELF_HOSTING.md).

## So funktioniert es

```mermaid
flowchart LR
    A["Computer des Absenders<br>verschlüsselt"] -->|verschlüsselter Inhalt| S["Secrex-Server<br>speichert nur verschlüsselten Inhalt"]
    S -->|einmal| B["Computer des Empfängers<br>entschlüsselt"]
    A -.->|ID und Passwort, vom Absender mitgeteilt| B
```

1. **Verschlüsseln.** Die CLI des Absenders erzeugt ein zufälliges Passwort und verschlüsselt damit den Text und die Dateien. Nur der verschlüsselte Inhalt geht an den Server.
2. **Speichern.** Die CLI berechnet aus dem Passwort noch einen zweiten Wert, den Nachweis, und sendet ihn mit. Der Server behält nur einen Hash des Nachweises, der mit Argon2id erzeugt wird. Mit dem Hash kann er einen Nachweis prüfen, aber weder den Nachweis noch das Passwort daraus berechnen. Der verschlüsselte Text liegt in einer Datenbank, die mit dem Schlüssel aus `.env` noch einmal verschlüsselt ist. Jeder verschlüsselte Anhang ist eine eigene Datei.
3. **Einmal herausgeben.** Die CLI des Empfängers berechnet den Nachweis aus demselben Passwort und sendet ihn. Ist er richtig, gibt der Server den verschlüsselten Inhalt an diesen Empfänger heraus und weist von da an alle anderen ab. Damit beginnt eine Lesesitzung von höchstens 5 Minuten, und `Session expires at` zeigt ihr Ende. Bis dahin kann nur dieselbe Sitzung den Inhalt noch einmal abrufen.
4. **Entschlüsseln und löschen.** Die CLI des Empfängers entschlüsselt den Inhalt mit dem Passwort. Wenn das Geheimnis einen Anhang hat oder mit einem Code gesendet wurde, weist die CLI den Server danach an, den gespeicherten Inhalt sofort zu löschen. Sonst löscht ihn der Server, wenn die Lesesitzung abgelaufen ist. Ein Geheimnis, das niemand öffnet, wird bei Ablauf gelöscht, nach 7 Tagen, wenn du keine kürzere Zeit wählst.

Der Server erhält nie das Passwort, den Klartext oder die Namen der Dateien. Er kennt die ID, die Größe, die Zeitpunkte und weiß, ob das Geheimnis geöffnet wurde.

**Mit einem öffentlichen Schlüssel** (`--to-key`) gibt es kein Passwort. Der Empfänger hat zwei Schlüssel, die zusammengehören: Was mit dem öffentlichen Schlüssel verschlüsselt ist, lässt sich nur mit dem privaten Schlüssel entschlüsseln, und dieser bleibt auf dem Computer des Empfängers. Die CLI des Absenders erzeugt einen zufälligen Schlüssel, verschlüsselt damit den Inhalt und verschlüsselt diesen zufälligen Schlüssel mit dem öffentlichen Schlüssel. Der Server speichert beides und kann keines davon entschlüsseln.

**Mit einem Code** (`--to-code`) erzeugt `secrex receive --wait` beim Empfänger die beiden Schlüssel und sendet den öffentlichen Schlüssel an den Server, wo ihn die CLI des Absenders abholt. Der Code enthält den Fingerabdruck des öffentlichen Schlüssels, einen kurzen Wert, der daraus berechnet wird. Die CLI des Absenders berechnet ihn noch einmal und sendet nichts, wenn er abweicht. Der Server kann den Schlüssel also nicht austauschen. Siehe [Sicherheit und Datenschutz](docs/SECURITY_MODEL.md#who-provides-the-public-key).

Mit einem öffentlichen Schlüssel oder einem Code wird der Nachweis aus dem zufälligen Schlüssel berechnet. Die Schritte 3 und 4 sind gleich: Der Server gibt den Inhalt nur einmal heraus und löscht ihn dann.

Die CLI verbindet sich nur mit TLS 1.3 und dem hybriden Post-Quanten-Schlüsselaustausch X25519MLKEM768. Was das schützt und was nicht: [Post-Quanten-Kryptografie](docs/SECURITY_MODEL.md#post-quantum-cryptography)

## Der Closed-Source-Dienst secrex.scaletag.top

`secrex.scaletag.top` betreibt einen anderen Server, dessen Code nicht in diesem Repository liegt. Er behandelt verschlüsselten Inhalt auf die gleiche Weise, und alle `secrex`-Befehle oben funktionieren mit ihm ohne `--host`. Dieselbe CLI unterstützt auch seine zusätzlichen Funktionen, die der Open-Source-Server nicht hat:

- **Konten und API-Tokens**, auf einem Computer gespeichert mit [`secrex init`](docs/CLI_GUIDE.md#set-up-a-computer) oder `secrex token set`. Die Website listet die gesendeten Geheimnisse auf und zeigt, ob sie gelesen wurden.
- **[`secrex status`](docs/CLI_GUIDE.md#check-this-computer)** prüft den Token und den öffentlichen Schlüssel eines Computers.
- **[Veröffentlichte öffentliche Schlüssel](docs/CLI_GUIDE.md#public-keys-of-an-account)**, um nur mit der E-Mail-Adresse eines Kontos zu senden. Die Schlüssel kommen vom Server. Mit `--expect-fingerprint` sendet die CLI nur, wenn sie den Fingerabdruck haben, den du angibst.
- **[Öffentliche Schlüssel von Personen ohne Konto](docs/CLI_GUIDE.md#deliver-a-public-key-without-an-account)**, die der Inhaber eines Kontos auf der Website bestätigt.
- **[Eingang](docs/CLI_GUIDE.md#inbox)**, eine Liste der ungelesenen Geheimnisse, die an ein Konto gesendet wurden.
- **[E-Mail](docs/CLI_GUIDE.md#send-by-email)** an den Empfänger mit der ID, ohne das Passwort.
- **[Vereinbarte Schlüssel](docs/CLI_GUIDE.md#use-a-preset-key)**, um einen festgelegten Schlüssel für viele Geheimnisse zu verwenden.
- **Website in 9 Sprachen**, auf Wunsch mit Zwei-Faktor-Authentifizierung für die Anmeldung und für Änderungen an den öffentlichen Schlüsseln eines Kontos.

So registrierst du dich und nutzt diese Funktionen: <https://secrex.scaletag.top/help>

## Mehr

Die folgenden Seiten sind auf Englisch. Die Dokumente in `docs/` gibt es auch auf Chinesisch.

- [Dateien senden](docs/CLI_GUIDE.md#send-files) · [Mit einem Code senden](docs/CLI_GUIDE.md#send-with-a-code) · [Öffentliche Schlüssel](docs/CLI_GUIDE.md#public-keys) · [Ein Geheimnis widerrufen](docs/CLI_GUIDE.md#cancel-a-secret) · [In der CI verwenden](docs/CI.md) · [Alle Optionen](docs/CLI_GUIDE.md)
- [Häufige Probleme](docs/TROUBLESHOOTING.md) · [Sicherheit und Datenschutz](docs/SECURITY_MODEL.md)
- [Entwicklung](docs/DEVELOPMENT.md) · [CLI-Referenz für Skripte](cli/README.md)

Lizenz: [MIT](LICENSE), für die CLI und den Open-Source-Server in diesem Repository.

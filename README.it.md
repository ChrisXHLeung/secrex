# Secrex

[English](README.md) · [中文](README.zh-CN.md) · [日本語](README.ja.md) · [한국어](README.ko.md) · [Français](README.fr.md) · [Português](README.pt.md) · [Español](README.es.md) · [Deutsch](README.de.md) · Italiano

Invia una password, una nota oppure un file o una cartella di piccole dimensioni che si possono aprire una sola volta. Tutto viene cifrato sul tuo computer prima del caricamento, e il server conserva solo il contenuto cifrato.

Questo repository contiene due programmi open source ([MIT](LICENSE)):

- **CLI** ([`cli/`](cli/)): il comando `secrex`, da usare nel terminale. Il mittente lo usa per cifrare e inviare il contenuto, il destinatario per aprirlo e decifrarlo.
- **Server** ([`server/`](server/)): un programma da eseguire sul tuo server Linux, come file singolo o in un container Docker. Conserva il contenuto cifrato, lo consegna una sola volta e lo elimina. Non ha account, email, pagine web né interfaccia di amministrazione.

**Per impostazione predefinita, la CLI si collega a `secrex.scaletag.top`. Con `--host` indichi il tuo server.** `secrex.scaletag.top` è un servizio a codice chiuso con [funzioni aggiuntive](#il-servizio-a-codice-chiuso-secrexscaletagtop). Gli esempi seguenti usano il tuo server, con il nome di dominio `secrex.example.com`: [Eseguire il proprio server](#eseguire-il-proprio-server).

## Installazione

Sia il mittente sia il destinatario eseguono questo comando, che installa la CLI di questo repository. In seguito, [`secrex --update`](docs/CLI_GUIDE.md#update-and-uninstall) la sostituisce con l’ultima versione pubblicata.

```sh
curl -fsSL https://secrex.scaletag.top/cli/install.sh | bash
```

Eseguilo in Git Bash o WSL su Windows (x64), oppure nel terminale su Linux (x64) o su un Mac con chip Apple. Se l’ultima riga inizia con `Open a new terminal`, apri poi un nuovo terminale. `secrex version` mostra la versione installata. [Altre informazioni sull’installazione](docs/CLI_GUIDE.md#install)

## Inviare con un codice

Due persone stanno risolvendo insieme un problema e a una serve una password che ha l’altra. Il destinatario esegue questo comando e lo lascia in esecuzione:

```sh
secrex receive --wait --host secrex.example.com
```

Il comando mostra un codice (`Code`):

```text
Code: ABCD-EFGH-2345.0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
It works for one secret, until 2030-01-01T09:15:00Z. The sender runs:

  secrex send --to-code ABCD-EFGH-2345.0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef --host secrex.example.com

Waiting for the secret. Press Ctrl+C to stop.
```

Il destinatario dà il codice al mittente, che esegue il comando mostrato:

```sh
secrex send --to-code ABCD-EFGH-2345.0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef --host secrex.example.com
```

Il mittente scrive il testo, che dopo pochi secondi appare nel terminale del destinatario. Non ci sono password né ID da comunicare. Il codice vale 15 minuti, oppure 1 ora con `--expires 1h`. Per inviare un file o una cartella, aggiungi `--attach certificates`. Dettagli: [Inviare con un codice](docs/CLI_GUIDE.md#send-with-a-code)

## Usare un menu

In un terminale, `secrex -it` chiede tutto passo dopo passo:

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

Per esempio, per inviare un testo con una password, scegli `1` (Send, inviare) e segui 3 passaggi:

1. **How will they open it? (Come lo aprirà l’altra persona?)** Scegli `1` (Give them a password, darle una password). Secrex ne crea una casuale.
2. **What do you send? (Che cosa invii?)** Scegli `1`, scrivi il testo e premi due volte Ctrl+D.
3. **Check and confirm (Controllare e confermare)** Digita `y` per inviare. `o` apre le opzioni, per esempio la scadenza del segreto.

Il menu mostra poi l’ID, la password (una sola volta) e il comando per il destinatario.

Esc torna alla schermata precedente, anche mentre scrivi. Backspace cancella un carattere. In un elenco numerato, anche `b` torna indietro.

Con un token API del [servizio a codice chiuso](#il-servizio-a-codice-chiuso-secrexscaletagtop), il menu offre più funzioni. Dettagli: [Usare il menu](docs/CLI_GUIDE.md#use-the-menu)

## Esempio: inviare un certificato dalla CI

Un job di CI ha creato un certificato con Let's Encrypt nella cartella `certificates`. Invia la cartella:

```sh
secrex send --attach certificates --host secrex.example.com --json > secrex.json
```

`secrex.json` contiene poi l’ID (`id`) e una nuova password casuale (`password`). Al destinatario servono entrambi. Se è una persona, esegue questo comando e inserisce la password:

```sh
secrex receive EXAMPLE-ID-NOT-REAL-0A --host secrex.example.com
```

Il destinatario può essere anche un job di CI, con l’ID nella variabile `SECREX_ID` e la password in `SECREX_KEY`. La CLI legge `SECREX_KEY` automaticamente:

```sh
secrex receive "$SECREX_ID" --host secrex.example.com --attachments-dir received
```

I file si trovano poi in `received/certificates`. Workflow completi per entrambi i job: [Usare Secrex nella CI](docs/CI.md)

## Inviare e aprire a mano

Non serve un account. Esegui:

```sh
secrex send --host secrex.example.com
```

Scrivi o incolla il testo, poi premi due volte Ctrl+D. Se hai appena premuto Invio e sei su una nuova riga, basta una volta:

```text
Type or paste the text, then press Ctrl+D to send (twice if not on a new line) or Ctrl+C to cancel.
Guest Wi-Fi password: example-only-1234
Share URL:   https://secrex.example.com/secrex/EXAMPLE-ID-NOT-REAL-0A
Expires at:  2030-01-01T10:00:00Z
Password:    EXAMPLE-PASSWORD-NOT-REAL-00000000000000000
Revoke code: EXAMPLE-ID-NOT-REAL-0A.EXAMPLE-REVOKE-CODE-NOT-REAL-00000000000000
Secret ID:   EXAMPLE-ID-NOT-REAL-0A
```

Al destinatario servono il `Secret ID` e la `Password`. Lo `Share URL` contiene l’ID, e `secrex receive` lo accetta al posto dell’ID. Non è una pagina web: con il tuo server, un browser mostra solo `{"error":"Endpoint not found."}`. Sotto queste righe, Secrex mostra anche il comando che il destinatario deve eseguire:

```sh
secrex receive EXAMPLE-ID-NOT-REAL-0A --host secrex.example.com
```

Il destinatario inserisce la password come chiave di estrazione (extraction key). Mentre la scrive, non appare nulla. Poi vede il testo:

```text
Extraction key or password (input is hidden):
Guest Wi-Fi password: example-only-1234
Decrypted secret (text: 39 bytes, attachments: 0, saved: 0). Session expires at 2030-01-01T09:20:00Z.
```

Un segreto (il contenuto che invii) si può aprire una sola volta. Il testo viene mostrato ma non salvato. Sbagliare a scrivere la password non consuma il segreto. Un file o una cartella allegati vengono salvati in una nuova cartella che ha per nome la data e l’ora, ad esempio `secrex-20300101-091500`. Lì viene salvato anche il titolo, un breve testo di massimo 120 caratteri che il mittente può aggiungere da un file con `--title-file title.txt`.

Per inviare un file o una cartella invece di scrivere un testo, il mittente aggiunge `--attach`:

```sh
secrex send --attach certificates --host secrex.example.com
```

## Inviare a una chiave pubblica, senza password

Il destinatario crea una sola volta una coppia di chiavi:

```sh
secrex keygen
```

```text
Private key: saved to /home/sam/.config/secrex/identity.txt (0600)
Public key:
age1pq1EXAMPLE-PUBLIC-KEY-NOT-REAL
```

La vera chiave pubblica è una riga di circa 2.000 caratteri. Il destinatario la dà al mittente, per esempio in un file. Il mittente usa la chiave stessa o il percorso del file, qui `partner.pub`, e invia la cartella `certificates`:

```sh
secrex send --to-key partner.pub --attach certificates --host secrex.example.com
```

Al posto di una password, l’output contiene una riga `Public keys:`. Al destinatario serve solo l’ID: esegue un comando, che trova automaticamente la chiave privata:

```sh
secrex receive EXAMPLE-ID-NOT-REAL-0A --host secrex.example.com
```

Le chiavi create da `secrex keygen` sono chiavi ibride post-quantistiche (ML-KEM-768 con X25519). Secrex cifra solo per chiavi di questo tipo. Altre informazioni: [Chiavi pubbliche](docs/CLI_GUIDE.md#public-keys)

## Revocare un segreto

Il mittente ha allegato la cartella sbagliata e nessuno ha ancora aperto il segreto. Salva nel file `revoke.txt` il codice di revoca mostrato da `secrex send`, solo il codice, senza le parole `Revoke code:`, ed esegue:

```sh
secrex revoke --revoke-file revoke.txt --host secrex.example.com
```

Secrex mostra `Unopened secret revoked.` e il segreto non si può più aprire. Una volta che è stato aperto, non si può più revocare. Dettagli: [Revocare un segreto](docs/CLI_GUIDE.md#cancel-a-secret)

## Eseguire il proprio server

Con il tuo server si possono inviare testi (fino a 12.000 byte) e file (fino a 5 MiB compressi) con una password, una chiave pubblica o un codice, scegliere quando scade un segreto (15 minuti, 1 ora, 1 giorno o 7 giorni) e revocarlo. Chiunque possa raggiungere il server può usarlo.

Ti servono un server Linux con processore x64 o ARM64 e un nome di dominio che punti al server, con le porte 80 e 443 aperte. I comandi usano `curl` e `openssl`. Sostituisci `secrex.example.com` con il tuo nome di dominio.

### 1. Creare la configurazione

Questo comando crea il file `.env` con il tuo indirizzo e una nuova chiave casuale per il database. Entrambi i modi di eseguire il server lo usano:

```sh
(umask 077; printf 'PUBLIC_ORIGIN=https://secrex.example.com\nDB_ENCRYPTION_KEY=%s\n' "$(openssl rand -hex 32)" > .env)
```

### 2. Avviare il server

Scegli un modo ed esegui i suoi comandi nella cartella che contiene `.env`.

**Come file singolo.** Scarica il programma, rendilo eseguibile e avvialo. Questi comandi sono per x64, dove `uname -m` mostra `x86_64`. Per ARM64, dove mostra `aarch64`, scrivi `secrex-server-linux-arm64` alla fine dell’indirizzo:

```sh
curl -fL -o secrex-server https://github.com/ChrisXHLeung/secrex/releases/latest/download/secrex-server-linux-amd64
chmod +x secrex-server
./secrex-server --env-file .env
```

Il server mostra `Secrex server listening on 127.0.0.1:9999` e resta in esecuzione in questo terminale finché non premi Ctrl+C. Può fermarsi anche quando chiudi il terminale. Per tenerlo attivo in background e avviarlo insieme al computer, [eseguilo come servizio](docs/SELF_HOSTING.md#run-the-single-file-as-a-service). I suoi dati si trovano nella cartella `data`.

**In un container.** Ti servono Docker e Git. Crea l’immagine; la prima volta richiede diversi minuti:

```sh
git clone https://github.com/ChrisXHLeung/secrex.git
docker build -t secrex ./secrex
```

Poi avvia il container. Viene eseguito in background e i suoi dati si trovano nel volume `secrex-server-data`:

```sh
docker run -d --name secrex --restart unless-stopped \
  --publish 127.0.0.1:9999:9999 \
  --env-file .env \
  --volume secrex-server-data:/var/lib/secrex/data \
  --read-only --tmpfs /tmp:rw,noexec,nosuid,size=64m \
  --cap-drop=ALL --security-opt=no-new-privileges:true \
  secrex
```

### 3. Controllare

Esegui questo comando sul server. Con il file singolo, usa un secondo terminale:

```sh
curl http://127.0.0.1:9999/readyz
```

La risposta contiene `"status":"ok"`.

### 4. Aggiungere HTTPS

Questo passaggio è obbligatorio, perché la CLI si collega solo tramite HTTPS. Caddy è un programma che riceve le connessioni HTTPS per il tuo nome di dominio e le inoltra alla porta 9999. Ottiene automaticamente il certificato per HTTPS.

[Installa Caddy](https://caddyserver.com/docs/install) 2.10.0 o successivo con il pacchetto per il tuo sistema. `caddy version` mostra la versione. Sui sistemi diversi da Debian e Ubuntu, avvialo con `sudo systemctl enable --now caddy`. Il file `/etc/caddy/Caddyfile` incluso nel pacchetto contiene un sito web di esempio. Sostituisci tutto il contenuto con queste tre righe. Se Caddy serve già altri tuoi siti web, aggiungi invece le righe alla fine:

```caddyfile
secrex.example.com {
    reverse_proxy 127.0.0.1:9999
}
```

Fai rileggere il file a Caddy:

```sh
sudo systemctl reload caddy
```

Controlla il server con il suo nome di dominio:

```sh
curl https://secrex.example.com/readyz
```

La risposta contiene `"status":"ok"`, come nel passaggio 3. Ottenere il certificato può richiedere un po’ di tempo: se `curl` mostra un errore, eseguilo di nuovo poco dopo. nginx e altri dettagli: [Aggiungere HTTPS](docs/SELF_HOSTING.md#4-add-https)

Da quel momento, il mittente e il destinatario aggiungono a ogni comando `--host` con il tuo nome di dominio, come negli esempi precedenti. Backup, aggiornamenti e impostazioni sono descritti in [Ospitare Secrex in proprio](docs/SELF_HOSTING.md).

## Come funziona

```mermaid
flowchart LR
    A["Computer del mittente<br>cifra"] -->|contenuto cifrato| S["Server Secrex<br>conserva solo il contenuto cifrato"]
    S -->|una sola volta| B["Computer del destinatario<br>decifra"]
    A -.->|ID e password, comunicati dal mittente| B
```

1. **Cifrare.** La CLI del mittente crea una password casuale e la usa per cifrare il testo e i file. Al server arriva solo il contenuto cifrato.
2. **Conservare.** Dalla password la CLI calcola anche un secondo valore, la prova, e lo invia insieme al contenuto. Il server conserva solo un hash della prova, creato con Argon2id. Con l’hash può controllare una prova, ma non può ricavarne né la prova né la password. Il testo cifrato si trova in un database, cifrato ancora una volta con la chiave in `.env`, e ogni allegato cifrato è un file separato.
3. **Consegnare una sola volta.** La CLI del destinatario calcola la prova dalla stessa password e la invia. Se è corretta, il server consegna il contenuto cifrato a questo destinatario e da quel momento rifiuta chiunque altro. Inizia così una sessione di lettura di massimo 5 minuti, e `Session expires at` ne mostra la fine. Fino ad allora, solo la stessa sessione può ottenere di nuovo il contenuto.
4. **Decifrare ed eliminare.** La CLI del destinatario decifra il contenuto con la password. Se il segreto ha un allegato o è stato inviato con un codice, la CLI dice poi al server di eliminare subito ciò che conserva. Negli altri casi, il server lo elimina quando la sessione di lettura è scaduta. Un segreto che nessuno apre viene eliminato alla scadenza, dopo 7 giorni se non scegli un tempo più breve.

Il server non riceve mai la password, il testo in chiaro né i nomi dei file. Conosce l’ID, la dimensione, le date e gli orari, e sa se il segreto è stato aperto.

**Con una chiave pubblica** (`--to-key`) non c’è nessuna password. Il destinatario ha due chiavi che formano una coppia: ciò che è cifrato con la chiave pubblica si può decifrare solo con la chiave privata, che resta sul computer del destinatario. La CLI del mittente crea una chiave casuale, cifra con essa il contenuto e cifra questa chiave casuale con la chiave pubblica. Il server conserva entrambi e non può decifrare nessuno dei due.

**Con un codice** (`--to-code`), il comando `secrex receive --wait` del destinatario crea le due chiavi e invia la chiave pubblica al server, da cui la prende la CLI del mittente. Il codice contiene l’impronta della chiave pubblica, un valore breve calcolato a partire da essa. La CLI del mittente la ricalcola e non invia nulla se è diversa, quindi il server non può sostituire la chiave. Vedi [Sicurezza e privacy](docs/SECURITY_MODEL.md#who-provides-the-public-key).

Con una chiave pubblica o un codice, la prova viene calcolata dalla chiave casuale. I passaggi 3 e 4 sono gli stessi: il server consegna il contenuto una sola volta e poi lo elimina.

La CLI si collega solo con TLS 1.3 e lo scambio di chiavi ibrido post-quantistico X25519MLKEM768. Che cosa protegge e che cosa no: [Crittografia post-quantistica](docs/SECURITY_MODEL.md#post-quantum-cryptography)

## Il servizio a codice chiuso secrex.scaletag.top

`secrex.scaletag.top` esegue un altro server, il cui codice non si trova in questo repository. Tratta il contenuto cifrato nello stesso modo, e tutti i comandi `secrex` visti sopra funzionano con esso senza `--host`. La stessa CLI supporta anche le sue funzioni aggiuntive, che il server open source non ha:

- **Account e token API**, salvati su un computer con [`secrex init`](docs/CLI_GUIDE.md#set-up-a-computer) o `secrex token set`. Il sito elenca i segreti inviati e mostra se ciascuno è stato letto.
- **[`secrex status`](docs/CLI_GUIDE.md#check-this-computer)**, che controlla il token e la chiave pubblica di un computer.
- **[Chiavi pubbliche pubblicate](docs/CLI_GUIDE.md#public-keys-of-an-account)**, per inviare conoscendo solo l’email di un account. Le chiavi arrivano dal server; con `--expect-fingerprint`, la CLI invia solo se hanno l’impronta che indichi.
- **[Chiavi pubbliche di persone senza account](docs/CLI_GUIDE.md#deliver-a-public-key-without-an-account)**, che il titolare di un account conferma sul sito.
- **[In arrivo](docs/CLI_GUIDE.md#inbox)**, l’elenco dei segreti non letti inviati a un account.
- **[Email](docs/CLI_GUIDE.md#send-by-email)** al destinatario con l’ID, senza la password.
- **[Chiavi predefinite](docs/CLI_GUIDE.md#use-a-preset-key)**, per usare una stessa chiave concordata per molti segreti.
- **Sito in 9 lingue**, con autenticazione a due fattori facoltativa per l’accesso e per la modifica delle chiavi pubbliche di un account.

Come registrarsi e usarle: <https://secrex.scaletag.top/help>

## Altre informazioni

Le pagine seguenti sono in inglese. I documenti in `docs/` sono disponibili anche in cinese.

- [Inviare file](docs/CLI_GUIDE.md#send-files) · [Inviare con un codice](docs/CLI_GUIDE.md#send-with-a-code) · [Chiavi pubbliche](docs/CLI_GUIDE.md#public-keys) · [Revocare un segreto](docs/CLI_GUIDE.md#cancel-a-secret) · [Usare nella CI](docs/CI.md) · [Tutte le opzioni](docs/CLI_GUIDE.md)
- [Problemi comuni](docs/TROUBLESHOOTING.md) · [Sicurezza e privacy](docs/SECURITY_MODEL.md)
- [Sviluppo](docs/DEVELOPMENT.md) · [Riferimento della CLI per gli script](cli/README.md)

Licenza: [MIT](LICENSE), per la CLI e il server open source di questo repository.

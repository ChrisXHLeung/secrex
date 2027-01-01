# Secrex

[English](README.md) · [中文](README.zh-CN.md) · [日本語](README.ja.md) · [한국어](README.ko.md) · Français · [Português](README.pt.md) · [Español](README.es.md) · [Deutsch](README.de.md) · [Italiano](README.it.md)

Envoyez un mot de passe, une note, ou un petit fichier ou dossier qui ne peut être ouvert qu’une seule fois. Tout est chiffré sur votre ordinateur avant l’envoi, et le serveur ne conserve que le contenu chiffré.

Ce dépôt contient deux programmes open source ([MIT](LICENSE)) :

- **CLI** ([`cli/`](cli/)) : la commande `secrex`, à utiliser dans un terminal. L’expéditeur s’en sert pour chiffrer et envoyer le contenu, et le destinataire pour l’ouvrir et le déchiffrer.
- **Serveur** ([`server/`](server/)) : un programme à exécuter sur votre propre serveur Linux, sous forme de fichier unique ou dans un conteneur Docker. Il conserve le contenu chiffré, le remet une seule fois, puis le supprime. Il n’a ni comptes, ni e-mails, ni pages web, ni interface d’administration.

**Par défaut, la CLI se connecte à `secrex.scaletag.top`. `--host` indique votre propre serveur.** `secrex.scaletag.top` est un service à code source fermé qui a des [fonctions supplémentaires](#le-service-à-code-source-fermé-secrexscaletagtop). Les exemples ci-dessous utilisent votre propre serveur, avec le nom de domaine `secrex.example.com` : [Exécuter votre propre serveur](#exécuter-votre-propre-serveur).

## Installation

L’expéditeur et le destinataire exécutent tous deux cette commande, qui installe la CLI de ce dépôt. Par la suite, [`secrex --update`](docs/CLI_GUIDE.md#update-and-uninstall) la remplace par la dernière version publiée.

```sh
curl -fsSL https://secrex.scaletag.top/cli/install.sh | bash
```

Exécutez-la dans Git Bash ou WSL sous Windows (x64), ou dans le terminal sous Linux (x64) ou sur un Mac avec puce Apple. Si la dernière ligne commence par `Open a new terminal`, ouvrez ensuite un nouveau terminal. `secrex version` affiche la version installée. [En savoir plus sur l’installation](docs/CLI_GUIDE.md#install)

## Envoyer avec un code

Deux personnes cherchent ensemble la cause d’un problème, et l’une a besoin d’un mot de passe que l’autre possède. Le destinataire exécute cette commande et la laisse en cours d’exécution :

```sh
secrex receive --wait --host secrex.example.com
```

Elle affiche un code (`Code`) :

```text
Code: ABCD-EFGH-2345.0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
It works for one secret, until 2030-01-01T09:15:00Z. The sender runs:

  secrex send --to-code ABCD-EFGH-2345.0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef --host secrex.example.com

Waiting for the secret. Press Ctrl+C to stop.
```

Le destinataire donne le code à l’expéditeur, qui exécute la commande affichée :

```sh
secrex send --to-code ABCD-EFGH-2345.0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef --host secrex.example.com
```

L’expéditeur saisit le texte, qui apparaît quelques secondes plus tard dans le terminal du destinataire. Il n’y a ni mot de passe ni ID à transmettre. Le code est valable 15 minutes, ou 1 heure avec `--expires 1h`. Pour envoyer un fichier ou un dossier, ajoutez `--attach certificates`. Détails : [Envoyer avec un code](docs/CLI_GUIDE.md#send-with-a-code)

## Utiliser un menu

Dans un terminal, `secrex -it` demande tout, étape par étape :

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

Par exemple, pour envoyer un texte avec un mot de passe, choisissez `1` (Send, envoyer), puis suivez 3 étapes :

1. **How will they open it? (Comment le destinataire va-t-il l’ouvrir ?)** Choisissez `1` (Give them a password, lui donner un mot de passe). Secrex en crée un aléatoire.
2. **What do you send? (Qu’envoyez-vous ?)** Choisissez `1`, saisissez le texte et appuyez deux fois sur Ctrl+D.
3. **Check and confirm (Vérifier et confirmer)** Saisissez `y` pour envoyer. `o` ouvre les options, par exemple la date d’expiration du secret.

Le menu affiche ensuite l’ID, le mot de passe (une seule fois) et la commande destinée au destinataire.

Échap revient à l’écran précédent, même pendant la saisie. Retour arrière efface un caractère. Dans une liste numérotée, `b` revient aussi en arrière.

Avec un jeton d’API du [service à code source fermé](#le-service-à-code-source-fermé-secrexscaletagtop), le menu offre plus de possibilités. Détails : [Utiliser le menu](docs/CLI_GUIDE.md#use-the-menu)

## Exemple : envoyer un certificat depuis la CI

Un job de CI a créé un certificat avec Let's Encrypt dans le dossier `certificates`. Il envoie ce dossier :

```sh
secrex send --attach certificates --host secrex.example.com --json > secrex.json
```

`secrex.json` contient alors l’ID (`id`) et un nouveau mot de passe aléatoire (`password`). Le destinataire a besoin des deux. Si c’est une personne, elle exécute cette commande et saisit le mot de passe :

```sh
secrex receive EXAMPLE-ID-NOT-REAL-0A --host secrex.example.com
```

Le destinataire peut aussi être un job de CI, avec l’ID dans la variable `SECREX_ID` et le mot de passe dans `SECREX_KEY`. La CLI lit `SECREX_KEY` d’elle-même :

```sh
secrex receive "$SECREX_ID" --host secrex.example.com --attachments-dir received
```

Les fichiers se trouvent alors dans `received/certificates`. Workflows complets des deux jobs : [Utiliser Secrex dans la CI](docs/CI.md)

## Envoyer et ouvrir à la main

Vous n’avez pas besoin de compte. Exécutez :

```sh
secrex send --host secrex.example.com
```

Saisissez ou collez le texte, puis appuyez deux fois sur Ctrl+D. Si vous venez d’appuyer sur Entrée et que le curseur est sur une nouvelle ligne, une seule fois suffit :

```text
Type or paste the text, then press Ctrl+D to send (twice if not on a new line) or Ctrl+C to cancel.
Guest Wi-Fi password: example-only-1234
Share URL:   https://secrex.example.com/secrex/EXAMPLE-ID-NOT-REAL-0A
Expires at:  2030-01-01T10:00:00Z
Password:    EXAMPLE-PASSWORD-NOT-REAL-00000000000000000
Revoke code: EXAMPLE-ID-NOT-REAL-0A.EXAMPLE-REVOKE-CODE-NOT-REAL-00000000000000
Secret ID:   EXAMPLE-ID-NOT-REAL-0A
```

Le destinataire a besoin du `Secret ID` et du `Password`. Le `Share URL` contient l’ID, et `secrex receive` l’accepte à la place de l’ID. Ce n’est pas une page web : avec votre propre serveur, un navigateur n’affiche que `{"error":"Endpoint not found."}`. Sous ces lignes, Secrex affiche aussi la commande que le destinataire doit exécuter :

```sh
secrex receive EXAMPLE-ID-NOT-REAL-0A --host secrex.example.com
```

Il saisit le mot de passe comme clé d’extraction (extraction key). La saisie reste invisible. Le texte s’affiche ensuite :

```text
Extraction key or password (input is hidden):
Guest Wi-Fi password: example-only-1234
Decrypted secret (text: 39 bytes, attachments: 0, saved: 0). Session expires at 2030-01-01T09:20:00Z.
```

Un secret (le contenu que vous envoyez) ne s’ouvre qu’une seule fois. Le texte est affiché, mais pas enregistré. Une faute de frappe dans le mot de passe ne consomme pas le secret. Un fichier ou un dossier joint est enregistré dans un nouveau dossier nommé d’après la date et l’heure, par exemple `secrex-20300101-091500`. Le titre y est enregistré aussi : c’est un texte court, de 120 caractères au maximum, que l’expéditeur peut ajouter depuis un fichier avec `--title-file title.txt`.

Pour envoyer un fichier ou un dossier au lieu de saisir un texte, l’expéditeur ajoute `--attach` :

```sh
secrex send --attach certificates --host secrex.example.com
```

## Envoyer à une clé publique, sans mot de passe

Le destinataire crée une seule fois une paire de clés :

```sh
secrex keygen
```

```text
Private key: saved to /home/sam/.config/secrex/identity.txt (0600)
Public key:
age1pq1EXAMPLE-PUBLIC-KEY-NOT-REAL
```

La vraie clé publique est une ligne d’environ 2 000 caractères. Le destinataire la donne à l’expéditeur, par exemple dans un fichier. L’expéditeur indique la clé elle-même ou le chemin du fichier, ici `partner.pub`, et envoie le dossier `certificates` :

```sh
secrex send --to-key partner.pub --attach certificates --host secrex.example.com
```

À la place d’un mot de passe, la sortie contient une ligne `Public keys:`. Le destinataire n’a besoin que de l’ID et exécute une commande, qui trouve d’elle-même la clé privée :

```sh
secrex receive EXAMPLE-ID-NOT-REAL-0A --host secrex.example.com
```

Les clés créées par `secrex keygen` sont des clés hybrides post-quantiques (ML-KEM-768 avec X25519). Secrex ne chiffre que pour des clés de ce type. En savoir plus : [Clés publiques](docs/CLI_GUIDE.md#public-keys)

## Révoquer un secret

L’expéditeur a joint le mauvais dossier, et personne n’a encore ouvert le secret. Il enregistre dans le fichier `revoke.txt` le code de révocation affiché par `secrex send`, uniquement le code, sans les mots `Revoke code:`, puis exécute :

```sh
secrex revoke --revoke-file revoke.txt --host secrex.example.com
```

Secrex affiche `Unopened secret revoked.`, et le secret ne peut plus être ouvert. Cela ne fonctionne plus une fois qu’il a été ouvert. Détails : [Révoquer un secret](docs/CLI_GUIDE.md#cancel-a-secret)

## Exécuter votre propre serveur

Avec votre propre serveur, on peut envoyer du texte (jusqu’à 12 000 octets) et des fichiers (jusqu’à 5 MiB après compression) avec un mot de passe, une clé publique ou un code, choisir la durée de validité d’un secret (15 minutes, 1 heure, 1 jour ou 7 jours) et le révoquer. Toute personne qui peut joindre le serveur peut l’utiliser.

Il vous faut un serveur Linux avec un processeur x64 ou ARM64 et un nom de domaine qui pointe vers lui, avec les ports 80 et 443 ouverts. Les commandes utilisent `curl` et `openssl`. Remplacez `secrex.example.com` par votre nom de domaine.

### 1. Créer la configuration

Cette commande crée le fichier `.env` avec votre adresse et une nouvelle clé aléatoire pour la base de données. Les deux façons d’exécuter le serveur l’utilisent :

```sh
(umask 077; printf 'PUBLIC_ORIGIN=https://secrex.example.com\nDB_ENCRYPTION_KEY=%s\n' "$(openssl rand -hex 32)" > .env)
```

### 2. Démarrer le serveur

Choisissez une façon et exécutez ses commandes dans le dossier qui contient `.env`.

**Sous forme de fichier unique.** Téléchargez le programme, rendez-le exécutable et démarrez-le. Ces commandes sont pour x64, où `uname -m` affiche `x86_64`. Pour ARM64, où il affiche `aarch64`, écrivez `secrex-server-linux-arm64` à la fin de l’adresse :

```sh
curl -fL -o secrex-server https://github.com/ChrisXHLeung/secrex/releases/latest/download/secrex-server-linux-amd64
chmod +x secrex-server
./secrex-server --env-file .env
```

Il affiche `Secrex server listening on 127.0.0.1:9999` et s’exécute dans ce terminal jusqu’à ce que vous appuyiez sur Ctrl+C. Il peut aussi s’arrêter quand vous fermez le terminal. Pour qu’il reste actif en arrière-plan et démarre avec l’ordinateur, [exécutez-le en tant que service](docs/SELF_HOSTING.md#run-the-single-file-as-a-service). Ses données se trouvent dans le dossier `data`.

**Dans un conteneur.** Il vous faut Docker et Git. Construisez l’image, ce qui prend plusieurs minutes la première fois :

```sh
git clone https://github.com/ChrisXHLeung/secrex.git
docker build -t secrex ./secrex
```

Démarrez ensuite le conteneur. Il s’exécute en arrière-plan, et ses données se trouvent dans le volume `secrex-server-data` :

```sh
docker run -d --name secrex --restart unless-stopped \
  --publish 127.0.0.1:9999:9999 \
  --env-file .env \
  --volume secrex-server-data:/var/lib/secrex/data \
  --read-only --tmpfs /tmp:rw,noexec,nosuid,size=64m \
  --cap-drop=ALL --security-opt=no-new-privileges:true \
  secrex
```

### 3. Vérifier

Exécutez ceci sur le serveur. Avec le fichier unique, utilisez un second terminal :

```sh
curl http://127.0.0.1:9999/readyz
```

La réponse contient `"status":"ok"`.

### 4. Ajouter HTTPS

Cette étape est obligatoire, car la CLI ne se connecte qu’en HTTPS. Caddy est un programme qui reçoit les connexions HTTPS pour votre nom de domaine et les transmet au port 9999. Il obtient de lui-même le certificat nécessaire à HTTPS.

[Installez Caddy](https://caddyserver.com/docs/install) 2.10.0 ou une version ultérieure avec le paquet adapté à votre système. `caddy version` affiche la version. Sur les systèmes autres que Debian et Ubuntu, démarrez-le avec `sudo systemctl enable --now caddy`. Le fichier `/etc/caddy/Caddyfile` fourni avec le paquet contient un exemple de site web. Remplacez tout son contenu par ces trois lignes. Si Caddy sert déjà des sites web à vous, ajoutez plutôt ces lignes à la fin :

```caddyfile
secrex.example.com {
    reverse_proxy 127.0.0.1:9999
}
```

Faites relire le fichier à Caddy :

```sh
sudo systemctl reload caddy
```

Vérifiez le serveur avec son nom de domaine :

```sh
curl https://secrex.example.com/readyz
```

La réponse contient `"status":"ok"`, comme à l’étape 3. L’obtention du certificat peut prendre un moment ; si `curl` affiche une erreur, réessayez un peu plus tard. nginx et autres détails : [Ajouter HTTPS](docs/SELF_HOSTING.md#4-add-https)

L’expéditeur et le destinataire ajoutent ensuite `--host` avec votre nom de domaine à chaque commande, comme dans les exemples ci-dessus. Les sauvegardes, les mises à jour et les réglages sont décrits dans [Héberger Secrex soi-même](docs/SELF_HOSTING.md).

## Fonctionnement

```mermaid
flowchart LR
    A["Ordinateur de l’expéditeur<br>chiffre"] -->|contenu chiffré| S["Serveur Secrex<br>ne conserve que le contenu chiffré"]
    S -->|une seule fois| B["Ordinateur du destinataire<br>déchiffre"]
    A -.->|ID et mot de passe, donnés par l’expéditeur| B
```

1. **Chiffrer.** La CLI de l’expéditeur crée un mot de passe aléatoire et s’en sert pour chiffrer le texte et les fichiers. Seul le contenu chiffré part vers le serveur.
2. **Conserver.** À partir du mot de passe, la CLI calcule aussi une seconde valeur, la preuve, et l’envoie en même temps. Le serveur ne conserve qu’un hachage de la preuve, calculé avec Argon2id. Avec ce hachage, il peut vérifier une preuve, mais il ne peut en déduire ni la preuve ni le mot de passe. Le texte chiffré se trouve dans une base de données, elle-même chiffrée avec la clé du fichier `.env`, et chaque pièce jointe chiffrée est un fichier séparé.
3. **Remettre une seule fois.** La CLI du destinataire calcule la preuve à partir du même mot de passe et l’envoie. Si elle est correcte, le serveur remet le contenu chiffré à ce destinataire et refuse ensuite toute autre personne. Une session de lecture de 5 minutes au maximum commence alors, et `Session expires at` en indique la fin. Jusque-là, seule cette même session peut obtenir de nouveau le contenu.
4. **Déchiffrer et supprimer.** La CLI du destinataire déchiffre le contenu avec le mot de passe. Si le secret a une pièce jointe ou a été envoyé avec un code, la CLI demande ensuite au serveur de supprimer aussitôt ce qu’il conserve. Sinon, le serveur le supprime à l’expiration de la session de lecture. Un secret que personne n’ouvre est supprimé à son expiration, au bout de 7 jours sauf si vous choisissez une durée plus courte.

Le serveur ne reçoit jamais le mot de passe, le texte en clair ni les noms des fichiers. Il connaît l’ID, la taille, les dates et heures, et sait si le secret a été ouvert.

**Avec une clé publique** (`--to-key`), il n’y a pas de mot de passe. Le destinataire a deux clés qui vont ensemble : ce qui est chiffré avec la clé publique ne peut être déchiffré qu’avec la clé privée, qui reste sur l’ordinateur du destinataire. La CLI de l’expéditeur crée une clé aléatoire, chiffre le contenu avec elle, puis chiffre cette clé aléatoire avec la clé publique. Le serveur conserve les deux et ne peut déchiffrer ni l’un ni l’autre.

**Avec un code** (`--to-code`), c’est le `secrex receive --wait` du destinataire qui crée les deux clés et envoie la clé publique au serveur, où la CLI de l’expéditeur la récupère. Le code contient l’empreinte de la clé publique, une valeur courte calculée à partir d’elle. La CLI de l’expéditeur la recalcule et n’envoie rien si elle diffère : le serveur ne peut donc pas remplacer la clé. Voir [Sécurité et confidentialité](docs/SECURITY_MODEL.md#who-provides-the-public-key).

Avec une clé publique ou un code, la preuve est calculée à partir de la clé aléatoire. Les étapes 3 et 4 sont les mêmes : le serveur ne remet le contenu qu’une seule fois, puis le supprime.

La CLI ne se connecte qu’avec TLS 1.3 et l’échange de clés hybride post-quantique X25519MLKEM768. Ce que cela protège et ne protège pas : [Cryptographie post-quantique](docs/SECURITY_MODEL.md#post-quantum-cryptography)

## Le service à code source fermé secrex.scaletag.top

`secrex.scaletag.top` exécute un autre serveur, dont le code ne se trouve pas dans ce dépôt. Il traite le contenu chiffré de la même façon, et toutes les commandes `secrex` ci-dessus fonctionnent avec lui sans `--host`. La même CLI prend aussi en charge ses fonctions supplémentaires, que le serveur open source n’a pas :

- **Comptes et jetons d’API**, enregistrés sur un ordinateur avec [`secrex init`](docs/CLI_GUIDE.md#set-up-a-computer) ou `secrex token set`. Le site web liste les secrets envoyés et indique si chacun a été lu.
- **[`secrex status`](docs/CLI_GUIDE.md#check-this-computer)**, qui vérifie le jeton et la clé publique d’un ordinateur.
- **[Clés publiques publiées](docs/CLI_GUIDE.md#public-keys-of-an-account)**, pour envoyer en ne connaissant que l’adresse e-mail d’un compte. Les clés viennent du serveur ; avec `--expect-fingerprint`, la CLI n’envoie que si elles ont l’empreinte que vous indiquez.
- **[Clés publiques de personnes sans compte](docs/CLI_GUIDE.md#deliver-a-public-key-without-an-account)**, que le titulaire d’un compte confirme sur le site web.
- **[À recevoir](docs/CLI_GUIDE.md#inbox)**, la liste des secrets non lus envoyés à un compte.
- **[E-mail](docs/CLI_GUIDE.md#send-by-email)** au destinataire avec l’ID, sans le mot de passe.
- **[Clés prédéfinies](docs/CLI_GUIDE.md#use-a-preset-key)**, pour utiliser une même clé convenue pour de nombreux secrets.
- **Site web en 9 langues**, avec une authentification à deux facteurs facultative pour la connexion et pour la modification des clés publiques d’un compte.

Comment s’inscrire et les utiliser : <https://secrex.scaletag.top/help>

## En savoir plus

Les pages ci-dessous sont en anglais. Les documents de `docs/` existent aussi en chinois.

- [Envoyer des fichiers](docs/CLI_GUIDE.md#send-files) · [Envoyer avec un code](docs/CLI_GUIDE.md#send-with-a-code) · [Clés publiques](docs/CLI_GUIDE.md#public-keys) · [Révoquer un secret](docs/CLI_GUIDE.md#cancel-a-secret) · [Utiliser dans la CI](docs/CI.md) · [Toutes les options](docs/CLI_GUIDE.md)
- [Problèmes courants](docs/TROUBLESHOOTING.md) · [Sécurité et confidentialité](docs/SECURITY_MODEL.md)
- [Développement](docs/DEVELOPMENT.md) · [Référence de la CLI pour les scripts](cli/README.md)

Licence : [MIT](LICENSE), pour la CLI et le serveur open source de ce dépôt.

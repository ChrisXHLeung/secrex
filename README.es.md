# Secrex

[English](README.md) · [中文](README.zh-CN.md) · [日本語](README.ja.md) · [한국어](README.ko.md) · [Français](README.fr.md) · [Português](README.pt.md) · Español · [Deutsch](README.de.md) · [Italiano](README.it.md)

Envía una contraseña, una nota o un archivo o una carpeta pequeños que solo se pueden abrir una vez. Todo se cifra en tu ordenador antes de subirse, y el servidor guarda solo el contenido cifrado.

Este repositorio contiene dos programas de código abierto ([MIT](LICENSE)):

- **CLI** ([`cli/`](cli/)): el comando `secrex`, que se usa en el terminal. El remitente lo usa para cifrar y enviar el contenido, y el destinatario, para abrirlo y descifrarlo.
- **Servidor** ([`server/`](server/)): un programa que ejecutas en tu propio servidor Linux, como un solo archivo o en un contenedor Docker. Guarda el contenido cifrado, lo entrega una sola vez y lo elimina. No tiene cuentas, correo, páginas web ni interfaz de administración.

**De forma predeterminada, la CLI se conecta a `secrex.scaletag.top`. Con `--host` indicas tu propio servidor.** `secrex.scaletag.top` es un servicio de código cerrado con [funciones adicionales](#el-servicio-de-código-cerrado-secrexscaletagtop). Los ejemplos siguientes usan tu propio servidor, con el nombre de dominio `secrex.example.com`: [Ejecutar tu propio servidor](#ejecutar-tu-propio-servidor).

## Instalación

Tanto el remitente como el destinatario ejecutan este comando, que instala la CLI de este repositorio. Más adelante, [`secrex --update`](docs/CLI_GUIDE.md#update-and-uninstall) la sustituye por la última versión publicada.

```sh
curl -fsSL https://secrex.scaletag.top/cli/install.sh | bash
```

Ejecútalo en Git Bash o WSL en Windows (x64), o en el terminal en Linux (x64) o en un Mac con chip de Apple. Si la última línea empieza por `Open a new terminal`, abre después un terminal nuevo. `secrex version` muestra la versión instalada. [Más sobre la instalación](docs/CLI_GUIDE.md#install)

## Enviar con un código

Dos personas están resolviendo un problema juntas, y una necesita una contraseña que tiene la otra. El destinatario ejecuta este comando y lo deja en ejecución:

```sh
secrex receive --wait --host secrex.example.com
```

Muestra un código (`Code`):

```text
Code: ABCD-EFGH-2345.0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
It works for one secret, until 2030-01-01T09:15:00Z. The sender runs:

  secrex send --to-code ABCD-EFGH-2345.0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef --host secrex.example.com

Waiting for the secret. Press Ctrl+C to stop.
```

El destinatario le da el código al remitente, que ejecuta el comando mostrado:

```sh
secrex send --to-code ABCD-EFGH-2345.0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef --host secrex.example.com
```

El remitente escribe el texto, que aparece unos segundos después en el terminal del destinatario. No hay que comunicar ninguna contraseña ni ningún ID. El código es válido durante 15 minutos, o durante 1 hora con `--expires 1h`. Para enviar un archivo o una carpeta, añade `--attach certificates`. Detalles: [Enviar con un código](docs/CLI_GUIDE.md#send-with-a-code)

## Usar un menú

En un terminal, `secrex -it` lo pregunta todo paso a paso:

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

Por ejemplo, para enviar un texto con una contraseña, elige `1` (Send, enviar) y sigue 3 pasos:

1. **How will they open it? (¿Cómo lo abrirá la otra persona?)** Elige `1` (Give them a password, darle una contraseña). Secrex crea una aleatoria.
2. **What do you send? (¿Qué envías?)** Elige `1`, escribe el texto y pulsa Ctrl+D dos veces.
3. **Check and confirm (Revisar y confirmar)** Escribe `y` para enviar. `o` abre las opciones, por ejemplo cuándo caduca el secreto.

Después, el menú muestra el ID, la contraseña (una sola vez) y el comando para el destinatario.

Esc vuelve a la pantalla anterior, también mientras escribes. Retroceso borra un carácter. En una lista numerada, `b` también vuelve atrás.

Con un token de API del [servicio de código cerrado](#el-servicio-de-código-cerrado-secrexscaletagtop), el menú ofrece más funciones. Detalles: [Usar el menú](docs/CLI_GUIDE.md#use-the-menu)

## Ejemplo: enviar un certificado desde la CI

Un job de CI ha creado un certificado con Let's Encrypt en la carpeta `certificates`. Envía la carpeta:

```sh
secrex send --attach certificates --host secrex.example.com --json > secrex.json
```

`secrex.json` contiene entonces el ID (`id`) y una nueva contraseña aleatoria (`password`). El destinatario necesita ambos. Si es una persona, ejecuta este comando e introduce la contraseña:

```sh
secrex receive EXAMPLE-ID-NOT-REAL-0A --host secrex.example.com
```

El destinatario también puede ser un job de CI, con el ID en la variable `SECREX_ID` y la contraseña en `SECREX_KEY`. La CLI lee `SECREX_KEY` automáticamente:

```sh
secrex receive "$SECREX_ID" --host secrex.example.com --attachments-dir received
```

Los archivos quedan en `received/certificates`. Workflows completos de ambos jobs: [Usar Secrex en la CI](docs/CI.md)

## Enviar y abrir a mano

No necesitas una cuenta. Ejecuta:

```sh
secrex send --host secrex.example.com
```

Escribe o pega el texto y pulsa Ctrl+D dos veces. Si acabas de pulsar Intro y estás en una línea nueva, basta con una:

```text
Type or paste the text, then press Ctrl+D to send (twice if not on a new line) or Ctrl+C to cancel.
Guest Wi-Fi password: example-only-1234
Share URL:   https://secrex.example.com/secrex/EXAMPLE-ID-NOT-REAL-0A
Expires at:  2030-01-01T10:00:00Z
Password:    EXAMPLE-PASSWORD-NOT-REAL-00000000000000000
Revoke code: EXAMPLE-ID-NOT-REAL-0A.EXAMPLE-REVOKE-CODE-NOT-REAL-00000000000000
Secret ID:   EXAMPLE-ID-NOT-REAL-0A
```

El destinatario necesita el `Secret ID` y el `Password`. El `Share URL` contiene el ID, y `secrex receive` lo acepta en lugar del ID. No es una página web: en tu propio servidor, un navegador muestra solo `{"error":"Endpoint not found."}`. Debajo de estas líneas, Secrex muestra también el comando que ejecuta el destinatario:

```sh
secrex receive EXAMPLE-ID-NOT-REAL-0A --host secrex.example.com
```

El destinatario introduce la contraseña como clave de extracción (extraction key). No se ve mientras la escribe. Después ve el texto:

```text
Extraction key or password (input is hidden):
Guest Wi-Fi password: example-only-1234
Decrypted secret (text: 39 bytes, attachments: 0, saved: 0). Session expires at 2030-01-01T09:20:00Z.
```

Un secreto (el contenido que envías) solo se puede abrir una vez. El texto se muestra, pero no se guarda. Equivocarse al escribir la contraseña no gasta el secreto. Un archivo o una carpeta adjuntos se guardan en una carpeta nueva cuyo nombre es la fecha y la hora, como `secrex-20300101-091500`. Allí se guarda también el título, un texto corto de hasta 120 caracteres que el remitente puede añadir desde un archivo con `--title-file title.txt`.

Para enviar un archivo o una carpeta en lugar de escribir un texto, el remitente añade `--attach`:

```sh
secrex send --attach certificates --host secrex.example.com
```

## Enviar a una clave pública, sin contraseña

El destinatario crea una sola vez un par de claves:

```sh
secrex keygen
```

```text
Private key: saved to /home/sam/.config/secrex/identity.txt (0600)
Public key:
age1pq1EXAMPLE-PUBLIC-KEY-NOT-REAL
```

La clave pública real es una línea de unos 2000 caracteres. El destinatario se la da al remitente, por ejemplo en un archivo. El remitente usa la propia clave o la ruta del archivo, aquí `partner.pub`, y envía la carpeta `certificates`:

```sh
secrex send --to-key partner.pub --attach certificates --host secrex.example.com
```

En lugar de una contraseña, la salida tiene una línea `Public keys:`. El destinatario solo necesita el ID y ejecuta un comando, que encuentra la clave privada automáticamente:

```sh
secrex receive EXAMPLE-ID-NOT-REAL-0A --host secrex.example.com
```

Las claves que crea `secrex keygen` son claves híbridas poscuánticas (ML-KEM-768 con X25519). Secrex solo cifra para claves de este tipo. Más: [Claves públicas](docs/CLI_GUIDE.md#public-keys)

## Revocar un secreto

El remitente ha adjuntado la carpeta equivocada y nadie ha abierto todavía el secreto. Guarda en el archivo `revoke.txt` el código de revocación que mostró `secrex send`, solo el código, sin las palabras `Revoke code:`, y ejecuta:

```sh
secrex revoke --revoke-file revoke.txt --host secrex.example.com
```

Secrex muestra `Unopened secret revoked.`, y el secreto ya no se puede abrir. Esto no funciona una vez que se ha abierto. Detalles: [Revocar un secreto](docs/CLI_GUIDE.md#cancel-a-secret)

## Ejecutar tu propio servidor

Con tu propio servidor se pueden enviar textos (hasta 12 000 bytes) y archivos (hasta 5 MiB comprimidos) con una contraseña, una clave pública o un código, elegir cuándo caduca un secreto (15 minutos, 1 hora, 1 día o 7 días) y revocarlo. Cualquiera que pueda acceder al servidor puede usarlo.

Necesitas un servidor Linux con un procesador x64 o ARM64 y un nombre de dominio que apunte a él, con los puertos 80 y 443 abiertos. Los comandos usan `curl` y `openssl`. Sustituye `secrex.example.com` por tu nombre de dominio.

### 1. Crear la configuración

Este comando crea el archivo `.env` con tu dirección y una nueva clave aleatoria para la base de datos. Las dos formas de ejecutar el servidor lo usan:

```sh
(umask 077; printf 'PUBLIC_ORIGIN=https://secrex.example.com\nDB_ENCRYPTION_KEY=%s\n' "$(openssl rand -hex 32)" > .env)
```

### 2. Iniciar el servidor

Elige una forma y ejecuta sus comandos en la carpeta que contiene `.env`.

**Como un solo archivo.** Descarga el programa, hazlo ejecutable e inícialo. Estos comandos son para x64, donde `uname -m` muestra `x86_64`. Para ARM64, donde muestra `aarch64`, escribe `secrex-server-linux-arm64` al final de la dirección:

```sh
curl -fL -o secrex-server https://github.com/ChrisXHLeung/secrex/releases/latest/download/secrex-server-linux-amd64
chmod +x secrex-server
./secrex-server --env-file .env
```

Muestra `Secrex server listening on 127.0.0.1:9999` y se ejecuta en este terminal hasta que pulses Ctrl+C. También puede detenerse cuando cierras el terminal. Para que siga en segundo plano y se inicie junto con el equipo, [ejecútalo como servicio](docs/SELF_HOSTING.md#run-the-single-file-as-a-service). Sus datos están en la carpeta `data`.

**En un contenedor.** Necesitas Docker y Git. Crea la imagen, lo que tarda varios minutos la primera vez:

```sh
git clone https://github.com/ChrisXHLeung/secrex.git
docker build -t secrex ./secrex
```

Después, inicia el contenedor. Se ejecuta en segundo plano y sus datos están en el volumen `secrex-server-data`:

```sh
docker run -d --name secrex --restart unless-stopped \
  --publish 127.0.0.1:9999:9999 \
  --env-file .env \
  --volume secrex-server-data:/var/lib/secrex/data \
  --read-only --tmpfs /tmp:rw,noexec,nosuid,size=64m \
  --cap-drop=ALL --security-opt=no-new-privileges:true \
  secrex
```

### 3. Comprobarlo

Ejecuta esto en el servidor. Con un solo archivo, usa un segundo terminal:

```sh
curl http://127.0.0.1:9999/readyz
```

La respuesta contiene `"status":"ok"`.

### 4. Añadir HTTPS

Este paso es obligatorio, porque la CLI solo se conecta por HTTPS. Caddy es un programa que recibe las conexiones HTTPS para tu nombre de dominio y las pasa al puerto 9999. Obtiene automáticamente el certificado para HTTPS.

[Instala Caddy](https://caddyserver.com/docs/install) 2.10.0 o posterior con el paquete para tu sistema. `caddy version` muestra la versión. En sistemas que no sean Debian ni Ubuntu, inícialo con `sudo systemctl enable --now caddy`. El archivo `/etc/caddy/Caddyfile` que incluye el paquete contiene un sitio web de ejemplo. Sustituye todo su contenido por estas tres líneas. Si Caddy ya sirve sitios web tuyos, añade las líneas al final en lugar de sustituirlo:

```caddyfile
secrex.example.com {
    reverse_proxy 127.0.0.1:9999
}
```

Haz que Caddy vuelva a leer el archivo:

```sh
sudo systemctl reload caddy
```

Comprueba el servidor con su nombre de dominio:

```sh
curl https://secrex.example.com/readyz
```

La respuesta contiene `"status":"ok"`, como en el paso 3. Obtener el certificado puede tardar un poco, así que, si `curl` muestra un error, ejecútalo de nuevo algo más tarde. nginx y más detalles: [Añadir HTTPS](docs/SELF_HOSTING.md#4-add-https)

A partir de ahí, el remitente y el destinatario añaden `--host` con tu nombre de dominio a cada comando, como en los ejemplos anteriores. Las copias de seguridad, las actualizaciones y los ajustes están en [Alojar Secrex por tu cuenta](docs/SELF_HOSTING.md).

## Cómo funciona

```mermaid
flowchart LR
    A["Ordenador del remitente<br>cifra"] -->|contenido cifrado| S["Servidor Secrex<br>guarda solo el contenido cifrado"]
    S -->|una sola vez| B["Ordenador del destinatario<br>descifra"]
    A -.->|ID y contraseña, que da el remitente| B
```

1. **Cifrar.** La CLI del remitente crea una contraseña aleatoria y cifra con ella el texto y los archivos. Al servidor solo llega el contenido cifrado.
2. **Guardar.** A partir de la contraseña, la CLI calcula también un segundo valor, la prueba, y lo envía junto con el contenido. El servidor guarda solo un hash de la prueba, hecho con Argon2id. Con el hash puede comprobar una prueba, pero no puede calcular a partir de él ni la prueba ni la contraseña. El texto cifrado está en una base de datos, que se cifra una vez más con la clave de `.env`, y cada archivo adjunto cifrado es un archivo aparte.
3. **Entregar una sola vez.** La CLI del destinatario calcula la prueba a partir de la misma contraseña y la envía. Si es correcta, el servidor entrega el contenido cifrado a este destinatario y, desde ese momento, rechaza a todos los demás. Empieza entonces una sesión de lectura de 5 minutos como máximo, y `Session expires at` muestra cuándo termina. Hasta entonces, solo esa misma sesión puede volver a obtener el contenido.
4. **Descifrar y eliminar.** La CLI del destinatario descifra el contenido con la contraseña. Si el secreto tiene un archivo adjunto o se envió con un código, la CLI le indica al servidor que elimine de inmediato lo que guarda. En los demás casos, el servidor lo elimina cuando caduca la sesión de lectura. Un secreto que nadie abre se elimina cuando caduca, a los 7 días si no eliges un plazo más corto.

El servidor nunca recibe la contraseña, el texto original ni los nombres de los archivos. Conoce el ID, el tamaño, las fechas y horas, y si el secreto se ha abierto.

**Con una clave pública** (`--to-key`) no hay contraseña. El destinatario tiene dos claves que forman un par: lo que se cifra con la clave pública solo se puede descifrar con la clave privada, que permanece en el ordenador del destinatario. La CLI del remitente crea una clave aleatoria, cifra el contenido con ella y cifra esta clave aleatoria con la clave pública. El servidor guarda ambas cosas y no puede descifrar ninguna.

**Con un código** (`--to-code`), el `secrex receive --wait` del destinatario crea las dos claves y envía la clave pública al servidor, de donde la obtiene la CLI del remitente. El código contiene la huella de la clave pública, un valor corto calculado a partir de ella. La CLI del remitente la calcula de nuevo y no envía nada si no coincide, así que el servidor no puede cambiar la clave por otra. Consulta [Seguridad y privacidad](docs/SECURITY_MODEL.md#who-provides-the-public-key).

Con una clave pública o un código, la prueba se calcula a partir de la clave aleatoria. Los pasos 3 y 4 son los mismos: el servidor entrega el contenido una sola vez y después lo elimina.

La CLI se conecta solo con TLS 1.3 y el intercambio de claves híbrido poscuántico X25519MLKEM768. Qué protege esto y qué no: [Criptografía poscuántica](docs/SECURITY_MODEL.md#post-quantum-cryptography)

## El servicio de código cerrado secrex.scaletag.top

`secrex.scaletag.top` ejecuta otro servidor, cuyo código no está en este repositorio. Trata el contenido cifrado de la misma forma, y todos los comandos `secrex` anteriores funcionan con él sin `--host`. La misma CLI admite también sus funciones adicionales, que el servidor de código abierto no tiene:

- **Cuentas y tokens de API**, guardados en un ordenador con [`secrex init`](docs/CLI_GUIDE.md#set-up-a-computer) o `secrex token set`. El sitio web muestra los secretos enviados y si cada uno se ha leído.
- **[`secrex status`](docs/CLI_GUIDE.md#check-this-computer)**, que comprueba el token y la clave pública de un ordenador.
- **[Claves públicas publicadas](docs/CLI_GUIDE.md#public-keys-of-an-account)**, para enviar con solo el correo de una cuenta. Las claves vienen del servidor; con `--expect-fingerprint`, la CLI solo envía si tienen la huella que indicas.
- **[Claves públicas de personas sin cuenta](docs/CLI_GUIDE.md#deliver-a-public-key-without-an-account)**, que el titular de una cuenta confirma en el sitio web.
- **[Por recibir](docs/CLI_GUIDE.md#inbox)**, la lista de los secretos sin leer enviados a una cuenta.
- **[Correo](docs/CLI_GUIDE.md#send-by-email)** al destinatario con el ID, sin la contraseña.
- **[Claves predefinidas](docs/CLI_GUIDE.md#use-a-preset-key)**, para usar una misma clave acordada en muchos secretos.
- **Sitio web en 9 idiomas**, con autenticación en dos pasos opcional para iniciar sesión y para cambiar las claves públicas de una cuenta.

Cómo registrarse y usarlas: <https://secrex.scaletag.top/help>

## Más información

Las páginas siguientes están en inglés. Los documentos de `docs/` también tienen una versión en chino.

- [Enviar archivos](docs/CLI_GUIDE.md#send-files) · [Enviar con un código](docs/CLI_GUIDE.md#send-with-a-code) · [Claves públicas](docs/CLI_GUIDE.md#public-keys) · [Revocar un secreto](docs/CLI_GUIDE.md#cancel-a-secret) · [Usar en la CI](docs/CI.md) · [Todas las opciones](docs/CLI_GUIDE.md)
- [Problemas habituales](docs/TROUBLESHOOTING.md) · [Seguridad y privacidad](docs/SECURITY_MODEL.md)
- [Desarrollo](docs/DEVELOPMENT.md) · [Referencia de la CLI para scripts](cli/README.md)

Licencia: [MIT](LICENSE), para la CLI y el servidor de código abierto de este repositorio.

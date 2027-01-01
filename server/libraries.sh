#!/bin/sh
# Compiles SQLCipher and libcrypto of OpenSSL as static libraries for the server.
# Usage: libraries.sh DIRECTORY
# Needs a C compiler, make, perl, tclsh, curl and git. The Dockerfile runs it; docs/DEVELOPMENT.md shows how to do that by hand.
set -eu
target=$1
. "$(dirname "$0")/libraries.lock"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir -p "$target/include" "$target/lib" "$target/licenses"

fetch() {
  curl -fsSL --retry 3 -o "$work/$1.tar.gz" "$2"
  echo "$3  $work/$1.tar.gz" | sha256sum -c -
  mkdir "$work/$1"
  tar -xzf "$work/$1.tar.gz" -C "$work/$1" --strip-components=1
}

fetch openssl "https://github.com/openssl/openssl/releases/download/openssl-$OPENSSL_VERSION/openssl-$OPENSSL_VERSION.tar.gz" \
  "$OPENSSL_SHA256"
cd "$work/openssl"
# OpenSSL writes this time into the library. With a fixed one, every build gives the same bytes.
export SOURCE_DATE_EPOCH=1
# The server needs nothing but this library: no modules, and no openssl.cnf of the computer it runs on.
./Configure no-shared no-module no-autoload-config no-tests no-docs --prefix="$target" --openssldir="$target/ssl" > "$work/log" 2>&1 \
  && make -j "$(nproc)" build_generated libcrypto.a >> "$work/log" 2>&1 || { tail -n 50 "$work/log"; exit 1; }
cp libcrypto.a "$target/lib/"
cp LICENSE.txt "$target/licenses/OpenSSL.txt"

fetch sqlcipher "https://github.com/sqlcipher/sqlcipher/archive/refs/tags/v$SQLCIPHER_VERSION.tar.gz" "$SQLCIPHER_SHA256"
test "$(gzip -dc "$work/sqlcipher.tar.gz" | git get-tar-commit-id)" = "$SQLCIPHER_COMMIT"
cd "$work/sqlcipher"
# The options SQLCipher needs are in its README. Extensions cannot be loaded, and SQLCipher writes no messages of its own to
# the log of the server.
options="-DSQLITE_HAS_CODEC -DSQLCIPHER_CRYPTO_OPENSSL -DSQLITE_TEMP_STORE=2 -DSQLITE_THREADSAFE=1 \
  -DSQLITE_EXTRA_INIT=sqlcipher_extra_init -DSQLITE_EXTRA_INIT_MUTEXED=sqlcipher_extra_init \
  -DSQLITE_EXTRA_SHUTDOWN=sqlcipher_extra_shutdown -DSQLITE_OMIT_LOAD_EXTENSION -DHAVE_USLEEP=1 \
  -DSQLCIPHER_OMIT_DEFAULT_LOGGING"
include="-I$work/openssl/include"
./configure --with-tempstore=yes CFLAGS="$options $include" LDFLAGS="$target/lib/libcrypto.a" > "$work/log" 2>&1 \
  && make sqlite3.c >> "$work/log" 2>&1 || { tail -n 50 "$work/log"; exit 1; }
# shellcheck disable=SC2086
cc -O2 -fPIC -fstack-protector-strong $options "$include" -c sqlite3.c -o sqlite3.o
ar rcs "$target/lib/libsqlcipher.a" sqlite3.o
cp sqlite3.h "$target/include/"
cp LICENSE.md "$target/licenses/SQLCipher.txt"

# The Go driver links with -lsqlite3. This linker script stands for both libraries.
echo "GROUP ( $target/lib/libsqlcipher.a $target/lib/libcrypto.a )" > "$target/lib/libsqlite3.a"

# syntax=docker/dockerfile:1

# golang:1.27.5-alpine on 2027-01-01. Alpine has musl, with which the program can be linked completely statically.
FROM golang:1.27.5-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS toolchain
RUN apk add --no-cache build-base curl git linux-headers perl tcl \
  && apk info -v | grep -E '^(gcc|binutils|musl-dev)-[0-9]'

FROM toolchain AS libraries
COPY server/libraries.lock server/libraries.sh /build/
RUN /build/libraries.sh /opt/secrex

FROM toolchain AS build
ENV CGO_ENABLED=1 GOTOOLCHAIN=local GOFLAGS=-mod=readonly GOPROXY=https://proxy.golang.org \
  CGO_CFLAGS="-O2 -g -I/opt/secrex/include" CGO_LDFLAGS="-L/opt/secrex/lib"
COPY --from=libraries /opt/secrex /opt/secrex
WORKDIR /src
COPY server/go.mod server/go.sum ./
RUN go mod download && go mod verify
COPY server/assets ./assets
COPY server/cmd ./cmd
COPY server/internal ./internal
# The licenses in the program must be those of the sources.
RUN set -eu; \
  cd internal/licenses; \
  cmp OpenSSL.txt /opt/secrex/licenses/OpenSSL.txt; \
  cmp SQLCipher.txt /opt/secrex/licenses/SQLCipher.txt; \
  cmp Go.txt /usr/local/go/LICENSE; \
  cmp go-sqlite3.txt "$(go list -m -f '{{.Dir}}' github.com/mattn/go-sqlite3)/LICENSE"; \
  for name in crypto sys; do cmp "golang.org-x-$name.txt" "$(go list -m -f '{{.Dir}}' "golang.org/x/$name")/LICENSE"; done
ARG VERSION=dev
# Threads of C get 8 MiB for their stack, as on other systems. musl alone would give them 128 KiB.
RUN set -eu; \
  for program in secrex-server dbprobe; do \
    go build -trimpath -buildvcs=false -tags libsqlite3,sqlite_omit_load_extension,netgo,osusergo \
      -ldflags "-s -w -X main.version=${VERSION} -linkmode external -extldflags '-static -Wl,-z,stack-size=8388608'" \
      -o "/out/$program" "./cmd/$program"; \
    # It must not need any file of the system that it runs on.
    if readelf -lW "/out/$program" | grep -E 'INTERP|DYNAMIC'; then exit 1; fi; \
  done; \
  install -d -m 0700 /out/secrex/data; \
  install -d -m 0755 /out/licenses; \
  install -m 0644 internal/licenses/*.txt /out/licenses/

# For CI: reads the encrypted database in the tests. Never published.
FROM scratch AS dbprobe
COPY --from=build /out/dbprobe /app/dbprobe

# For CI: runs the Go tests. Never published. Go has no race detector for musl, so this stage uses Debian.
# golang:1.27.5-trixie on 2027-01-01.
FROM golang:1.27.5-trixie@sha256:9e90ede802d84ae4c908cea5ebd9751386bd5c925d94e51c45b38844341e4e50 AS test
RUN apt-get update && apt-get install -y --no-install-recommends tcl && rm -rf /var/lib/apt/lists/*
COPY server/libraries.lock server/libraries.sh /build/
RUN /build/libraries.sh /opt/secrex
ENV CGO_ENABLED=1 GOTOOLCHAIN=local GOFLAGS=-mod=readonly \
  CGO_CFLAGS="-O2 -g -I/opt/secrex/include" CGO_LDFLAGS="-L/opt/secrex/lib -lm"
WORKDIR /src
COPY server/go.mod server/go.sum ./
RUN go mod download
COPY server/assets ./assets
COPY server/cmd ./cmd
COPY server/internal ./internal
CMD ["go", "test", "-race", "-count=1", "-v", "-tags", "libsqlite3,sqlite_omit_load_extension,sqlite_serialize", "./..."]

# The server. The last stage, so it is what a build without --target makes.
FROM scratch AS server
ARG TARGET_SHA=unknown
ARG IMAGE_SOURCE=https://github.com/ChrisXHLeung/secrex
LABEL org.opencontainers.image.title="Secrex Server" \
      org.opencontainers.image.description="Pure API server for Secrex end-to-end encrypted one-time secrets" \
      org.opencontainers.image.source="${IMAGE_SOURCE}" \
      org.opencontainers.image.revision="${TARGET_SHA}"
COPY --from=build /out/licenses /app/LICENSES
# With the directory around it, because COPY keeps only the modes of what is inside.
COPY --from=build --chown=10001:10001 /out/secrex /var/lib/secrex
COPY --from=build /out/secrex-server /app/secrex-server
WORKDIR /app
ENV NODE_ENV=production \
    HOST=0.0.0.0 \
    PORT=9999 \
    DATA_DIR=/var/lib/secrex/data \
    APP_REVISION=${TARGET_SHA}
EXPOSE 9999
USER 10001:10001
HEALTHCHECK --interval=15s --timeout=5s --start-period=15s --retries=3 CMD ["/app/secrex-server", "healthcheck"]
ENTRYPOINT ["/app/secrex-server"]

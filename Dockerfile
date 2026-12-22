# syntax=docker/dockerfile:1

FROM node:24-bookworm-slim AS builder

RUN apt-get update \
  && apt-get install -y --no-install-recommends python3 make g++ \
  && rm -rf /var/lib/apt/lists/*

WORKDIR /app

COPY server/package.json server/package-lock.json ./
RUN npm ci --omit=dev --no-audit --no-fund

FROM node:24-bookworm-slim AS runtime

ARG TARGET_SHA=unknown
ARG IMAGE_SOURCE=https://github.com/ChrisXHLeung/secrex

LABEL org.opencontainers.image.title="Secrex Server" \
      org.opencontainers.image.description="Pure API server for Secrex end-to-end encrypted one-time secrets" \
      org.opencontainers.image.source="${IMAGE_SOURCE}" \
      org.opencontainers.image.revision="${TARGET_SHA}"

RUN groupadd --gid 10001 secrex \
  && useradd --uid 10001 --gid 10001 --home-dir /app --no-create-home --shell /usr/sbin/nologin secrex \
  && mkdir -p /app /var/lib/secrex/data \
  && chown 10001:10001 /var/lib/secrex/data \
  && chmod 0700 /var/lib/secrex/data

WORKDIR /app

COPY --from=builder --chown=root:root /app/node_modules ./node_modules
COPY --chown=root:root server/package.json ./package.json
COPY --chown=root:root server/src ./src

ENV NODE_ENV=production \
    HOST=0.0.0.0 \
    PORT=9999 \
    DATA_DIR=/var/lib/secrex/data \
    APP_REVISION=${TARGET_SHA}

EXPOSE 9999

USER 10001:10001

HEALTHCHECK --interval=15s --timeout=5s --start-period=15s --retries=3 \
  CMD ["node", "-e", "fetch('http://127.0.0.1:9999/readyz').then(r=>process.exit(r.ok?0:1)).catch(()=>process.exit(1))"]

CMD ["node", "src/server.js"]

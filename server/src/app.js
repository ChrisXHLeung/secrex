import { readFileSync } from "node:fs";
import express from "express";
import { AppError } from "./errors.js";
import { createSecrexRouter } from "./secrex.js";

const installScript = readFileSync(new URL("./install.sh", import.meta.url), "utf8");

export function createApp(
  store,
  {
    origin = "http://127.0.0.1:9999",
    createLimit = 20,
    waitCreateLimit,
    waitLookupLimit,
    waitPollLimit,
    proxyHops = 0,
    instance = "single",
    revision = "v1",
    ready = () => store.ready(),
  } = {},
) {
  const url = new URL(origin);
  if (!["http:", "https:"].includes(url.protocol) || url.origin !== origin) {
    throw new Error("PUBLIC_ORIGIN must be an origin without a trailing slash");
  }
  const secure = url.protocol === "https:";
  const app = express();
  app.disable("x-powered-by");
  app.disable("etag");
  app.set("trust proxy", proxyHops);

  app.use((_req, res, next) => {
    res.set({
      "Cache-Control": "no-store, max-age=0",
      "X-Content-Type-Options": "nosniff",
      "Referrer-Policy": "no-referrer",
      "X-Frame-Options": "DENY",
      "Content-Security-Policy":
        "default-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'",
    });
    if (secure) res.set("Strict-Transport-Security", "max-age=31536000");
    next();
  });

  app.use("/api", (req, _res, next) => {
    if (req.method !== "POST") return next();
    const requestOrigin = req.get("origin");
    if (requestOrigin !== origin || !req.is("application/json")) {
      return next(new AppError(403, "Invalid request origin."));
    }
    next();
  });

  app.post(["/api/secrex", "/api/secrex/"], express.json({ limit: 8000000, strict: true }));
  app.use(express.json({ limit: "24kb", strict: true }));

  app.get("/healthz", (_req, res) => {
    res.json({ status: "ok", version: "1.0.0" });
  });

  app.get("/readyz", (_req, res) => {
    try {
      if (!ready()) return res.status(503).json({ status: "unavailable" });
      res.json({ status: "ok", instance, revision });
    } catch {
      res.status(503).json({ status: "unavailable" });
    }
  });

  app.get("/cli/install.sh", (_req, res) => {
    res.set("Content-Type", "text/plain; charset=utf-8").send(installScript);
  });

  app.use("/api/secrex", createSecrexRouter(store, {
    createLimit, waitCreateLimit, waitLookupLimit, waitPollLimit,
  }));

  app.use((_req, _res, next) => {
    next(new AppError(404, "Endpoint not found."));
  });

  app.use((err, _req, res, _next) => {
    const status =
      err instanceof AppError
        ? err.status
        : err.type === "entity.too.large"
          ? 413
          : err.type === "entity.parse.failed"
            ? 400
            : 500;
    const message =
      err instanceof AppError
        ? err.message
        : status === 413
          ? "The submitted content is too large."
          : status === 400
            ? "Invalid request format."
            : "The service is temporarily unavailable. Please try again.";
    // Never log request bodies, headers, credentials, tokens, or encryption keys.
    if (status === 500) console.error("Request failed:", err.code ?? err.name);
    res.status(status).json({ error: message });
  });

  return app;
}

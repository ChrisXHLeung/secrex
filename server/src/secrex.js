import { Router } from "express";
import { AppError } from "./errors.js";

const LIFETIME_MINUTES = new Set([15, 60, 1440, 10080]);
const MAX_BODY_BYTES = 65536;
const MAX_ATTACHMENT_BYTES = 5500000;
const byteLength = value => Buffer.byteLength(value, "base64url");

export function canonical(value, min, max = min) {
  if (
    typeof value !== "string" ||
    value.length > Math.ceil((max * 4) / 3) ||
    !/^[A-Za-z0-9_-]+$/.test(value)
  ) {
    return false;
  }
  const bytes = Buffer.from(value, "base64url");
  return bytes.length >= min && bytes.length <= max && bytes.toString("base64url") === value;
}

function readFields(value, fields) {
  if (
    !value ||
    typeof value !== "object" ||
    Array.isArray(value) ||
    Object.keys(value).length !== Object.keys(fields).length
  ) {
    throw new AppError(400, "Invalid Secrex request.");
  }
  for (const [key, sizes] of Object.entries(fields)) {
    if (!Object.hasOwn(value, key) || !canonical(value[key], ...sizes)) {
      throw new AppError(400, "Invalid Secrex request.");
    }
  }
  return value;
}

export function createSecrexRouter(store, { createLimit = 20, clock = () => store.clock() } = {}) {
  const router = Router();
  let windowStart = 0;
  let creations = 0;

  router.param("id", (_req, _res, next, id) => {
    if (!canonical(id, 16)) return next(new AppError(404, "Secret not found."));
    next();
  });

  router.post("/", async (req, res) => {
    if (!req.body || typeof req.body !== "object" || Array.isArray(req.body)) {
      throw new AppError(400, "Invalid Secrex request.");
    }
    const { expiresInMinutes, ...envelope } = req.body;
    const hasAttachment = Object.hasOwn(envelope, "attachment") || Object.hasOwn(envelope, "attachmentNonce");
    const input = readFields(envelope, {
      id: [16],
      claim: [32],
      // The upper limits of body and attachment are checked below: exceeding them is a 413 and not a 400.
      body: [17, Infinity],
      bodyNonce: [12],
      wrapped: [48],
      wrapNonce: [12],
      ...(hasAttachment ? { attachment: [17, Infinity], attachmentNonce: [12] } : {}),
    });
    if (expiresInMinutes !== undefined && !LIFETIME_MINUTES.has(expiresInMinutes)) {
      throw new AppError(400, "Invalid Secrex request.");
    }
    const revokeVerifier = req.get("X-Secrex-Revoke-Verifier");
    if (revokeVerifier !== undefined && !canonical(revokeVerifier, 32)) {
      throw new AppError(400, "Invalid Secrex request.");
    }
    if (
      byteLength(input.body) > MAX_BODY_BYTES ||
      (hasAttachment && byteLength(input.attachment) > MAX_ATTACHMENT_BYTES)
    ) {
      throw new AppError(413, "The submitted content is too large.");
    }
    const now = clock();
    if (now - windowStart >= 60000) {
      windowStart = now;
      creations = 0;
    }
    if (creations >= createLimit) {
      res.set("Retry-After", "60");
      throw new AppError(429, "Too many secrets are being created. Try again shortly.");
    }
    creations++;
    const lifetime = expiresInMinutes === undefined ? undefined : expiresInMinutes * 60000;
    const expiresAt = await store.create(input, revokeVerifier, lifetime);
    res.status(201).json({
      id: input.id,
      ...(revokeVerifier ? { revocable: true } : {}),
      ...(lifetime === undefined ? {} : { expiresAt }),
    });
  });

  router.post("/:id/claim", async (req, res) => {
    const { claim, session } = readFields(req.body, { claim: [32], session: [32] });
    const supportsAttachments = req.get("X-Secrex-Attachment") === "1";
    res.json(await store.claim(req.params.id, claim, session, supportsAttachments));
  });

  router.post("/:id/end", async (req, res) => {
    const { session } = readFields(req.body, { session: [32] });
    await store.end(req.params.id, session);
    res.sendStatus(204);
  });

  router.post("/:id/revoke", async (req, res) => {
    const { revoke } = readFields(req.body, { revoke: [32] });
    await store.revoke(req.params.id, revoke);
    res.sendStatus(204);
  });

  return router;
}

#!/usr/bin/env node
// Pure Node 24 zero-dependency trusted failure validator & advisory diagnosis runner.
// - Always runs from main's .github/scripts (never branch/PR code).
// - Job 1 (`validate`): verifies GitHub API run/attempt/jobs/artifacts provenance,
//   rejects forks/infra/setup failures, extracts ONLY strictly allowlisted numeric/enum
//   failure metrics from QA's sanitized evidence JSON, scans for secret patterns, and
//   writes sanitized-metrics.json + SHA-256. Never touches OPENAI_API_KEY.
// - Job 2 (`analyze`): verifies SHA-256, re-validates the strict allowlist schema and
//   secret-pattern guard before any outbound call, and performs at most one bounded
//   OpenAI API request (30s timeout, strict max_tokens, 0 retries).

import { createHash } from "node:crypto";
import { appendFileSync, lstatSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { inflateRawSync } from "node:zlib";

const EXPECTED_REPO_ID = 1507144666;
const EXPECTED_REPO_FULL_NAME = "ChrisXHLeung/secrex";
const EXPECTED_WORKFLOW_PATH = ".github/workflows/secrex-ci.yml";
const EXPECTED_WORKFLOW_NAME = "Secrex Isolated Verification";
const ALLOWED_BRANCHES = new Set(["main", "ChrisXHLeung/secrex-v1"]);

const MAX_ZIP_BYTES = 512 * 1024;
const MAX_ZIP_ENTRIES = 16;
const MAX_EVIDENCE_BYTES = 256 * 1024;
const MAX_METRICS_BYTES = 64 * 1024;
const MAX_JSON_DEPTH = 10;
const MAX_CHECKS = 500;
const MAX_FAILED_CHECKS_EXPORT = 50;
const GITHUB_API_TIMEOUT_MS = 15_000;
const OPENAI_TIMEOUT_MS = 30_000;
const OPENAI_MAX_TOKENS = 600;
const OPENAI_MODEL_RE = /^[a-z0-9][a-z0-9._-]{1,63}$/i;

const SHA40_RE = /^[0-9a-f]{40}$/;
const SHA256_RE = /^[0-9a-f]{64}$/;
const DIGITS_RE = /^[1-9][0-9]{0,18}$/;
const CHECK_NAME_RE = /^(?:[a-z0-9][a-z0-9._-]{0,63}|GET \/[a-z0-9/_-]{1,40})$/;
const OS_RE = /^[a-z0-9_-]{1,20}$/i;
const NODE_VER_RE = /^v\d{1,3}\.\d{1,3}\.\d{1,3}(?:-[a-z0-9.-]{1,20})?$/i;
const GO_VER_RE = /^go version go\d{1,2}\.\d{1,3}(?:\.\d{1,3})? [a-z0-9_]+\/[a-z0-9_]+$/;
const SAFE_SHORT_TOKEN_RE = /^[a-z0-9][a-z0-9 ._-]{0,63}$/i;

// Exact allowed keys inside QA check `expected` / `actual` metric objects (from tests/secrex-e2e.mjs).
const ALLOWED_METRIC_KEYS = new Set([
  "exit_code",
  "http_status",
  "json",
  "semantic",
  "bytes",
  "sha256_equal",
  "identical",
  "populated",
  "encrypted_header",
  "clean",
  "winner",
  "denied",
  "expired",
  "payload",
  "revocations",
]);

const ALLOWED_EVIDENCE_TOP_KEYS = new Set([
  "source_sha",
  "actual_sha",
  "env",
  "checks",
  "counts",
  "diagnosis_status",
  "reason",
  "openai_api_key_accessed",
  "openai_calls",
]);

const ALLOWED_EVIDENCE_ENV_KEYS = new Set([
  "os",
  "node",
  "go",
  "runner",
  "run_id",
  "run_attempt",
]);

// Failed checks indicating infrastructure/toolchain/setup failure rather than a real test failure.
const INFRA_CHECK_NAMES = new Set([
  "infrastructure.report",
  "server.install",
  "tls.setup.ready",
]);

const SECRET_PATTERNS = Object.freeze([
  { name: "openai_key", re: /\bsk-(?:proj-|live-|test-)?[A-Za-z0-9_-]{16,}\b/ },
  { name: "github_token", re: /\b(?:gh[pousr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,})\b/ },
  { name: "aws_access_key", re: /\bAKIA[0-9A-Z]{16}\b/ },
  { name: "bearer_token", re: /\bBearer\s+[A-Za-z0-9._-]{16,}\b/i },
  { name: "private_key_pem", re: /-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----/ },
  { name: "hex_secret_64", re: /\b[0-9a-fA-F]{64}\b/ },
  { name: "url_with_query_or_creds", re: /https?:\/\/[^\s"'<>]*(?:\?|@)/i },
  { name: "workflow_command", re: /::(?:warning|error|notice|add-mask|debug|group|endgroup|stop-commands)::/i },
  { name: "control_char", re: /[\x00-\x08\x0b\x0c\x0e-\x1f\x7f]/ },
]);

function isPlainObject(value) {
  if (!value || typeof value !== "object" || Array.isArray(value)) return false;
  const proto = Object.getPrototypeOf(value);
  return proto === Object.prototype || proto === null;
}

function checkJsonDepth(value, depth = 0) {
  if (depth > MAX_JSON_DEPTH) return false;
  if (value === null || typeof value !== "object") return true;
  if (Array.isArray(value)) {
    for (const item of value) {
      if (!checkJsonDepth(item, depth + 1)) return false;
    }
    return true;
  }
  for (const val of Object.values(value)) {
    if (!checkJsonDepth(val, depth + 1)) return false;
  }
  return true;
}

function scanSecrets(text, { allowUrl = false } = {}) {
  const input = String(text ?? "");
  const hits = [];
  for (const { name, re } of SECRET_PATTERNS) {
    if (allowUrl && name === "url_with_query_or_creds") continue;
    if (re.test(input)) hits.push(name);
  }
  return hits;
}

function scrubSecret(text, secret) {
  let out = String(text ?? "");
  if (secret && secret.length >= 6) {
    out = out.split(secret).join("[REDACTED]");
  }
  return out;
}

function writeGitHubOutput(pairs) {
  const outPath = process.env.GITHUB_OUTPUT;
  if (!outPath) return;
  const lines = Object.entries(pairs).map(([k, v]) => `${k}=${String(v ?? "").replace(/[\r\n]/g, "")}`);
  appendFileSync(outPath, `${lines.join("\n")}\n`, "utf8");
}

function appendStepSummary(markdown) {
  const summaryPath = process.env.GITHUB_STEP_SUMMARY;
  if (!summaryPath) return;
  appendFileSync(summaryPath, `${markdown}\n`, "utf8");
}

function sha256Hex(bufferOrString) {
  return createHash("sha256").update(bufferOrString).digest("hex");
}

function isSafeIntOrIntArray(value, { allowNull = false } = {}) {
  if (value === null) return allowNull;
  if (typeof value === "number") return Number.isSafeInteger(value) && value >= -1 && value <= 100_000_000;
  if (Array.isArray(value)) {
    if (value.length > 16) return false;
    return value.every((item) => typeof item === "number" && Number.isSafeInteger(item) && item >= -1 && item <= 100_000_000);
  }
  return false;
}

function sanitizeMetricValue(value) {
  if (typeof value === "boolean") return { ok: true, value };
  if (!isPlainObject(value)) return { ok: false, reason: "metric_not_boolean_or_object" };
  const keys = Object.keys(value);
  if (keys.length > ALLOWED_METRIC_KEYS.size) return { ok: false, reason: "metric_too_many_keys" };
  const out = {};
  for (const k of keys) {
    if (!ALLOWED_METRIC_KEYS.has(k)) return { ok: false, reason: `metric_disallowed_key:${k}` };
    const v = value[k];
    if (typeof v === "boolean") {
      out[k] = v;
    } else if (isSafeIntOrIntArray(v, { allowNull: k === "http_status" || k === "exit_code" })) {
      out[k] = Array.isArray(v) ? [...v] : v;
    } else {
      return { ok: false, reason: `metric_disallowed_value:${k}` };
    }
  }
  return { ok: true, value: out };
}

function validateMetricsPayload(metrics) {
  if (!isPlainObject(metrics)) return { ok: false, reason: "metrics_not_object" };
  const expectedKeys = [
    "schemaVersion",
    "repo",
    "workflowPath",
    "workflowName",
    "event",
    "branch",
    "headSha",
    "runId",
    "runAttempt",
    "failedJob",
    "failedStep",
    "runtime",
    "counts",
    "failedChecks",
  ];
  const actualKeys = Object.keys(metrics);
  if (actualKeys.length !== expectedKeys.length || !expectedKeys.every((k) => Object.hasOwn(metrics, k))) {
    return { ok: false, reason: "metrics_key_mismatch" };
  }
  if (metrics.schemaVersion !== 1) return { ok: false, reason: "metrics_bad_schema_version" };
  if (metrics.repo !== EXPECTED_REPO_FULL_NAME) return { ok: false, reason: "metrics_bad_repo" };
  if (metrics.workflowPath !== EXPECTED_WORKFLOW_PATH) return { ok: false, reason: "metrics_bad_workflow_path" };
  if (metrics.workflowName !== EXPECTED_WORKFLOW_NAME) return { ok: false, reason: "metrics_bad_workflow_name" };
  if (!ALLOWED_BRANCHES.has(metrics.branch)) return { ok: false, reason: "metrics_bad_branch" };
  if (metrics.event !== "workflow_dispatch" && !(metrics.event === "push" && metrics.branch === "main")) {
    return { ok: false, reason: "metrics_bad_event_branch" };
  }
  if (typeof metrics.headSha !== "string" || !SHA40_RE.test(metrics.headSha)) {
    return { ok: false, reason: "metrics_bad_sha" };
  }
  if (!Number.isSafeInteger(metrics.runId) || metrics.runId <= 0) return { ok: false, reason: "metrics_bad_run_id" };
  if (!Number.isSafeInteger(metrics.runAttempt) || metrics.runAttempt <= 0) {
    return { ok: false, reason: "metrics_bad_run_attempt" };
  }
  if (typeof metrics.failedJob !== "string" || !SAFE_SHORT_TOKEN_RE.test(metrics.failedJob)) {
    return { ok: false, reason: "metrics_bad_failed_job" };
  }
  if (typeof metrics.failedStep !== "string" || !SAFE_SHORT_TOKEN_RE.test(metrics.failedStep)) {
    return { ok: false, reason: "metrics_bad_failed_step" };
  }
  if (!isPlainObject(metrics.runtime)) return { ok: false, reason: "metrics_bad_runtime" };
  const rtKeys = Object.keys(metrics.runtime);
  if (rtKeys.length !== 3 || !["os", "node", "go"].every((k) => Object.hasOwn(metrics.runtime, k))) {
    return { ok: false, reason: "metrics_bad_runtime_keys" };
  }
  if (typeof metrics.runtime.os !== "string" || !OS_RE.test(metrics.runtime.os)) {
    return { ok: false, reason: "metrics_bad_runtime_os" };
  }
  if (typeof metrics.runtime.node !== "string" || !NODE_VER_RE.test(metrics.runtime.node)) {
    return { ok: false, reason: "metrics_bad_runtime_node" };
  }
  if (metrics.runtime.go !== null && (typeof metrics.runtime.go !== "string" || !GO_VER_RE.test(metrics.runtime.go))) {
    return { ok: false, reason: "metrics_bad_runtime_go" };
  }
  if (!isPlainObject(metrics.counts)) return { ok: false, reason: "metrics_bad_counts" };
  const c = metrics.counts;
  const cKeys = Object.keys(c);
  if (cKeys.length !== 4 || !["total", "passed", "failed", "skipped"].every((k) => Object.hasOwn(c, k))) {
    return { ok: false, reason: "metrics_bad_counts_keys" };
  }
  for (const k of ["total", "passed", "failed", "skipped"]) {
    if (!Number.isSafeInteger(c[k]) || c[k] < 0 || c[k] > MAX_CHECKS) {
      return { ok: false, reason: `metrics_bad_count:${k}` };
    }
  }
  if (c.failed <= 0 || c.passed + c.failed + c.skipped !== c.total) {
    return { ok: false, reason: "metrics_inconsistent_counts" };
  }
  if (!Array.isArray(metrics.failedChecks) || metrics.failedChecks.length === 0 || metrics.failedChecks.length > MAX_FAILED_CHECKS_EXPORT) {
    return { ok: false, reason: "metrics_bad_failed_checks" };
  }
  for (const item of metrics.failedChecks) {
    if (!isPlainObject(item)) return { ok: false, reason: "metrics_failed_check_not_object" };
    const itemKeys = Object.keys(item);
    const allowedItemKeys = new Set(["check", "status", "expected", "actual", "exit_code", "http_status"]);
    if (!itemKeys.every((k) => allowedItemKeys.has(k))) {
      return { ok: false, reason: "metrics_failed_check_extra_key" };
    }
    if (typeof item.check !== "string" || !CHECK_NAME_RE.test(item.check) || INFRA_CHECK_NAMES.has(item.check)) {
      return { ok: false, reason: "metrics_bad_check_name" };
    }
    if (item.status !== "fail") return { ok: false, reason: "metrics_check_not_fail" };
    if (!sanitizeMetricValue(item.expected).ok || !sanitizeMetricValue(item.actual).ok) {
      return { ok: false, reason: "metrics_bad_check_values" };
    }
    if (Object.hasOwn(item, "exit_code") && !isSafeIntOrIntArray(item.exit_code, { allowNull: true })) {
      return { ok: false, reason: "metrics_bad_exit_code" };
    }
    if (Object.hasOwn(item, "http_status") && !isSafeIntOrIntArray(item.http_status, { allowNull: true })) {
      return { ok: false, reason: "metrics_bad_http_status" };
    }
  }
  const serialized = JSON.stringify(metrics);
  if (Buffer.byteLength(serialized, "utf8") > MAX_METRICS_BYTES) {
    return { ok: false, reason: "metrics_too_large" };
  }
  const secretHits = scanSecrets(serialized);
  if (secretHits.length > 0) {
    return { ok: false, reason: `metrics_secret_pattern:${secretHits[0]}` };
  }
  return { ok: true };
}

async function fetchBoundedBuffer(url, headers, maxBytes, timeoutMs) {
  const res = await fetch(url, {
    method: "GET",
    headers,
    redirect: "manual",
    signal: AbortSignal.timeout(timeoutMs),
  });
  if (res.status >= 300 && res.status < 400) {
    const location = res.headers.get("location") || "";
    if (!location.startsWith("https://")) {
      throw new Error("non_https_redirect");
    }
    // Never forward GitHub Authorization header to redirected blob host.
    const cleanHeaders = { ...headers };
    delete cleanHeaders.Authorization;
    delete cleanHeaders.authorization;
    const redirected = await fetch(location, {
      method: "GET",
      headers: cleanHeaders,
      redirect: "error",
      signal: AbortSignal.timeout(timeoutMs),
    });
    return readResponseBuffer(redirected, maxBytes);
  }
  return readResponseBuffer(res, maxBytes);
}

async function readResponseBuffer(res, maxBytes) {
  if (!res.ok) {
    throw new Error(`http_status_${res.status}`);
  }
  const contentLength = Number(res.headers.get("content-length") || "0");
  if (Number.isFinite(contentLength) && contentLength > maxBytes) {
    throw new Error("response_too_large");
  }
  const reader = res.body?.getReader();
  if (!reader) throw new Error("empty_response_body");
  const chunks = [];
  let total = 0;
  while (true) {
    const { done, value } = await reader.read();
    if (done) break;
    total += value.byteLength;
    if (total > maxBytes) {
      await reader.cancel().catch(() => {});
      throw new Error("response_exceeded_limit");
    }
    chunks.push(Buffer.from(value));
  }
  return Buffer.concat(chunks, total);
}

async function githubApiJson(path, token) {
  const url = `https://api.github.com${path}`;
  const res = await fetch(url, {
    method: "GET",
    headers: {
      Accept: "application/vnd.github+json",
      Authorization: `Bearer ${token}`,
      "X-GitHub-Api-Version": "2022-11-28",
      "User-Agent": "secrex-trusted-diagnosis",
    },
    redirect: "error",
    signal: AbortSignal.timeout(GITHUB_API_TIMEOUT_MS),
  });
  const buf = await readResponseBuffer(res, MAX_ZIP_BYTES);
  return JSON.parse(buf.toString("utf8"));
}

// Pure-Node bounded ZIP extractor reading central directory entries without external binaries.
function extractFileFromZip(zipBuf, allowedNames, maxUncompressedBytes) {
  // Locate End of Central Directory (EOCD) signature 0x06054b50 within last 64 KiB + 22 bytes.
  const minPos = Math.max(0, zipBuf.length - 65557);
  let eocdOffset = -1;
  for (let i = zipBuf.length - 22; i >= minPos; i--) {
    if (zipBuf.readUInt32LE(i) === 0x06054b50) {
      eocdOffset = i;
      break;
    }
  }
  if (eocdOffset < 0) return { ok: false, reason: "zip_missing_eocd" };

  const entryCount = zipBuf.readUInt16LE(eocdOffset + 10);
  const cdSize = zipBuf.readUInt32LE(eocdOffset + 12);
  const cdOffset = zipBuf.readUInt32LE(eocdOffset + 16);

  if (entryCount === 0 || entryCount > MAX_ZIP_ENTRIES) {
    return { ok: false, reason: "zip_entry_count_out_of_bounds" };
  }
  if (cdOffset + cdSize > zipBuf.length) {
    return { ok: false, reason: "zip_corrupt_central_directory" };
  }

  let offset = cdOffset;
  let matched = null;

  for (let i = 0; i < entryCount; i++) {
    if (offset + 46 > zipBuf.length || zipBuf.readUInt32LE(offset) !== 0x02014b50) {
      return { ok: false, reason: "zip_bad_cd_header" };
    }
    const method = zipBuf.readUInt16LE(offset + 10);
    const compressedSize = zipBuf.readUInt32LE(offset + 20);
    const uncompressedSize = zipBuf.readUInt32LE(offset + 24);
    const nameLen = zipBuf.readUInt16LE(offset + 28);
    const extraLen = zipBuf.readUInt16LE(offset + 30);
    const commentLen = zipBuf.readUInt16LE(offset + 32);
    const extAttrs = zipBuf.readUInt32LE(offset + 38);
    const localHeaderOffset = zipBuf.readUInt32LE(offset + 42);

    const nameEnd = offset + 46 + nameLen;
    if (nameEnd > zipBuf.length) return { ok: false, reason: "zip_truncated_name" };
    const name = zipBuf.slice(offset + 46, nameEnd).toString("utf8");
    offset = nameEnd + extraLen + commentLen;

    if (
      name.includes("\0") ||
      name.includes("\\") ||
      name.startsWith("/") ||
      name.split("/").includes("..")
    ) {
      return { ok: false, reason: "zip_unsafe_entry_path" };
    }
    const unixMode = (extAttrs >>> 16) & 0o170000;
    if (unixMode === 0o120000) {
      return { ok: false, reason: "zip_symlink_rejected" };
    }
    if (!allowedNames.has(name)) continue;
    if (matched) return { ok: false, reason: "zip_duplicate_evidence_entry" };
    if (uncompressedSize <= 0 || uncompressedSize > maxUncompressedBytes) {
      return { ok: false, reason: "zip_evidence_size_out_of_bounds" };
    }
    if (localHeaderOffset + 30 > zipBuf.length || zipBuf.readUInt32LE(localHeaderOffset) !== 0x04034b50) {
      return { ok: false, reason: "zip_bad_local_header" };
    }
    const lNameLen = zipBuf.readUInt16LE(localHeaderOffset + 26);
    const lExtraLen = zipBuf.readUInt16LE(localHeaderOffset + 28);
    const dataStart = localHeaderOffset + 30 + lNameLen + lExtraLen;
    const dataEnd = dataStart + compressedSize;
    if (dataEnd > zipBuf.length) return { ok: false, reason: "zip_truncated_data" };
    const raw = zipBuf.slice(dataStart, dataEnd);
    let data;
    if (method === 0) {
      data = raw;
    } else if (method === 8) {
      try {
        data = inflateRawSync(raw, { maxOutputLength: maxUncompressedBytes });
      } catch {
        return { ok: false, reason: "zip_inflate_failed_or_bomb" };
      }
    } else {
      return { ok: false, reason: `zip_unsupported_method_${method}` };
    }
    if (data.length <= 0 || data.length > maxUncompressedBytes) {
      return { ok: false, reason: "zip_uncompressed_limit_exceeded" };
    }
    matched = { name, data };
  }

  if (!matched) return { ok: false, reason: "zip_missing_evidence_json" };
  return { ok: true, ...matched };
}

function rejectValidation(reason) {
  console.log(`validation_eligible=false reason=${reason}`);
  writeGitHubOutput({ eligible: "false", metrics_sha256: "" });
  appendStepSummary(
    `## Secrex Trusted Failure Diagnosis — Validation Skipped\n\n- Eligible: \`false\`\n- Reason: \`${reason}\`\n- OpenAI calls: \`0\`\n`,
  );
  process.exit(0);
}

async function runValidate() {
  const token = process.env.GITHUB_TOKEN || "";
  const runIdRaw = process.env.TRIGGER_RUN_ID || "";
  const runAttemptRaw = process.env.TRIGGER_RUN_ATTEMPT || "";
  const repoIdRaw = process.env.TRIGGER_REPO_ID || "";
  const repoFullName = process.env.TRIGGER_REPO_FULL_NAME || "";
  const metricsOut = process.env.METRICS_OUT || "";

  if (!token) return rejectValidation("missing_github_token");
  if (!metricsOut) return rejectValidation("missing_metrics_out");
  if (!DIGITS_RE.test(runIdRaw) || !DIGITS_RE.test(runAttemptRaw)) {
    return rejectValidation("invalid_run_or_attempt_id");
  }
  if (repoIdRaw !== String(EXPECTED_REPO_ID) || repoFullName !== EXPECTED_REPO_FULL_NAME) {
    return rejectValidation("repo_context_mismatch");
  }

  const runId = Number(runIdRaw);
  const runAttempt = Number(runAttemptRaw);

  let run;
  try {
    run = await githubApiJson(
      `/repos/${EXPECTED_REPO_FULL_NAME}/actions/runs/${runId}/attempts/${runAttempt}`,
      token,
    );
  } catch {
    return rejectValidation("github_api_run_fetch_failed");
  }

  if (run?.id !== runId || run?.run_attempt !== runAttempt) {
    return rejectValidation("run_attempt_identity_mismatch");
  }
  if (run?.repository?.id !== EXPECTED_REPO_ID || run?.repository?.full_name !== EXPECTED_REPO_FULL_NAME) {
    return rejectValidation("base_repo_mismatch");
  }
  if (run?.head_repository?.id !== EXPECTED_REPO_ID) {
    return rejectValidation("fork_or_untrusted_head_repo");
  }
  if (run?.path !== EXPECTED_WORKFLOW_PATH || run?.name !== EXPECTED_WORKFLOW_NAME) {
    return rejectValidation("workflow_identity_mismatch");
  }
  if (!ALLOWED_BRANCHES.has(run?.head_branch)) {
    return rejectValidation("disallowed_head_branch");
  }
  const eventAllowed =
    run?.event === "workflow_dispatch" || (run?.event === "push" && run?.head_branch === "main");
  if (!eventAllowed) {
    return rejectValidation("disallowed_trigger_event");
  }
  if (typeof run?.head_sha !== "string" || !SHA40_RE.test(run.head_sha)) {
    return rejectValidation("invalid_head_sha");
  }
  if (run?.status !== "completed" || run?.conclusion !== "failure") {
    return rejectValidation("run_not_completed_failure");
  }

  let jobsResp;
  try {
    jobsResp = await githubApiJson(
      `/repos/${EXPECTED_REPO_FULL_NAME}/actions/runs/${runId}/attempts/${runAttempt}/jobs?per_page=100`,
      token,
    );
  } catch {
    return rejectValidation("github_api_jobs_fetch_failed");
  }

  const jobs = Array.isArray(jobsResp?.jobs) ? jobsResp.jobs : [];
  const verifyJob = jobs.find((j) => j?.name === "verify");
  if (!verifyJob || verifyJob.status !== "completed" || verifyJob.conclusion !== "failure") {
    return rejectValidation("verify_job_not_failed");
  }

  const steps = Array.isArray(verifyJob.steps)
    ? [...verifyJob.steps].sort((a, b) => (a.number ?? 0) - (b.number ?? 0))
    : [];
  const verifyStep = steps.find((s) => s?.name === "Verify once");
  if (!verifyStep) {
    return rejectValidation("verify_step_missing");
  }
  for (const step of steps) {
    if ((step.number ?? 0) < (verifyStep.number ?? 0)) {
      if (step.conclusion !== "success") {
        return rejectValidation("infra_or_setup_step_failed");
      }
    }
  }
  if (verifyStep.status !== "completed" || verifyStep.conclusion !== "failure") {
    return rejectValidation("verify_step_not_failed");
  }

  let artifactsResp;
  try {
    artifactsResp = await githubApiJson(
      `/repos/${EXPECTED_REPO_FULL_NAME}/actions/runs/${runId}/artifacts?per_page=100`,
      token,
    );
  } catch {
    return rejectValidation("github_api_artifacts_fetch_failed");
  }

  const expectedArtifactName = `secrex-ci-evidence-${runId}-${runAttempt}`;
  const artifacts = Array.isArray(artifactsResp?.artifacts) ? artifactsResp.artifacts : [];
  const targetArtifact = artifacts.find(
    (a) =>
      a?.name === expectedArtifactName &&
      a?.expired === false &&
      a?.workflow_run?.id === runId &&
      typeof a?.archive_download_url === "string" &&
      a.archive_download_url.startsWith("https://api.github.com/"),
  );
  if (!targetArtifact) {
    return rejectValidation("evidence_artifact_missing");
  }
  if (
    !Number.isSafeInteger(targetArtifact.size_in_bytes) ||
    targetArtifact.size_in_bytes <= 0 ||
    targetArtifact.size_in_bytes > MAX_ZIP_BYTES
  ) {
    return rejectValidation("evidence_artifact_size_out_of_bounds");
  }

  let zipBuf;
  try {
    zipBuf = await fetchBoundedBuffer(
      targetArtifact.archive_download_url,
      {
        Accept: "application/vnd.github+json",
        Authorization: `Bearer ${token}`,
        "X-GitHub-Api-Version": "2022-11-28",
        "User-Agent": "secrex-trusted-diagnosis",
      },
      MAX_ZIP_BYTES,
      GITHUB_API_TIMEOUT_MS,
    );
  } catch {
    return rejectValidation("evidence_artifact_download_failed");
  }

  const extracted = extractFileFromZip(
    zipBuf,
    new Set(["secrex-ci-evidence.json", "artifacts/secrex-ci-evidence.json"]),
    MAX_EVIDENCE_BYTES,
  );
  if (!extracted.ok) {
    return rejectValidation(extracted.reason);
  }

  const rawText = extracted.data.toString("utf8");
  const rawSecretHits = scanSecrets(rawText);
  if (rawSecretHits.length > 0) {
    return rejectValidation(`raw_evidence_secret_pattern:${rawSecretHits[0]}`);
  }

  let evidence;
  try {
    evidence = JSON.parse(rawText);
  } catch {
    return rejectValidation("evidence_invalid_json");
  }
  if (!checkJsonDepth(evidence) || !isPlainObject(evidence)) {
    return rejectValidation("evidence_bad_structure_or_depth");
  }
  const topKeys = Object.keys(evidence);
  if (topKeys.length !== ALLOWED_EVIDENCE_TOP_KEYS.size || !topKeys.every((k) => ALLOWED_EVIDENCE_TOP_KEYS.has(k))) {
    return rejectValidation("evidence_unexpected_top_keys");
  }
  if (evidence.actual_sha !== run.head_sha) {
    return rejectValidation("evidence_sha_mismatch");
  }
  if (typeof evidence.source_sha !== "string" || !SHA40_RE.test(evidence.source_sha)) {
    return rejectValidation("evidence_bad_source_sha");
  }
  if (!isPlainObject(evidence.env)) {
    return rejectValidation("evidence_bad_env");
  }
  const envKeys = Object.keys(evidence.env);
  if (envKeys.length !== ALLOWED_EVIDENCE_ENV_KEYS.size || !envKeys.every((k) => ALLOWED_EVIDENCE_ENV_KEYS.has(k))) {
    return rejectValidation("evidence_unexpected_env_keys");
  }
  if (String(evidence.env.run_id) !== String(runId) || String(evidence.env.run_attempt) !== String(runAttempt)) {
    return rejectValidation("evidence_run_attempt_mismatch");
  }
  if (typeof evidence.env.os !== "string" || !OS_RE.test(evidence.env.os)) {
    return rejectValidation("evidence_bad_env_os");
  }
  if (typeof evidence.env.node !== "string" || !NODE_VER_RE.test(evidence.env.node)) {
    return rejectValidation("evidence_bad_env_node");
  }
  if (
    evidence.env.go !== null &&
    (typeof evidence.env.go !== "string" || !GO_VER_RE.test(evidence.env.go))
  ) {
    return rejectValidation("evidence_bad_env_go");
  }

  if (!Array.isArray(evidence.checks) || evidence.checks.length === 0 || evidence.checks.length > MAX_CHECKS) {
    return rejectValidation("evidence_bad_checks_array");
  }
  if (!isPlainObject(evidence.counts)) {
    return rejectValidation("evidence_bad_counts");
  }

  let passedCount = 0;
  let failedCount = 0;
  const failedChecks = [];

  for (const entry of evidence.checks) {
    if (!isPlainObject(entry)) return rejectValidation("evidence_check_not_object");
    if (entry.actual_sha !== run.head_sha) return rejectValidation("evidence_check_sha_mismatch");
    if (String(entry.env?.run_id) !== String(runId) || String(entry.env?.run_attempt) !== String(runAttempt)) {
      return rejectValidation("evidence_check_run_mismatch");
    }
    if (typeof entry.check !== "string" || !CHECK_NAME_RE.test(entry.check)) {
      return rejectValidation("evidence_invalid_check_name");
    }
    if (entry.status !== "pass" && entry.status !== "fail") {
      return rejectValidation("evidence_invalid_check_status");
    }
    const exp = sanitizeMetricValue(entry.expected);
    const act = sanitizeMetricValue(entry.actual);
    if (!exp.ok || !act.ok) {
      return rejectValidation("evidence_disallowed_metric_field");
    }
    if (entry.status === "pass") {
      passedCount++;
      continue;
    }
    failedCount++;
    if (INFRA_CHECK_NAMES.has(entry.check)) {
      return rejectValidation(`infra_check_failure:${entry.check}`);
    }
    if (failedChecks.length < MAX_FAILED_CHECKS_EXPORT) {
      const sanitizedCheck = {
        check: entry.check,
        status: "fail",
        expected: exp.value,
        actual: act.value,
      };
      if (Object.hasOwn(entry, "exit_code") && entry.exit_code !== undefined) {
        if (!isSafeIntOrIntArray(entry.exit_code, { allowNull: true })) {
          return rejectValidation("evidence_bad_check_exit_code");
        }
        sanitizedCheck.exit_code = Array.isArray(entry.exit_code) ? [...entry.exit_code] : entry.exit_code;
      }
      if (Object.hasOwn(entry, "http_status") && entry.http_status !== undefined) {
        if (!isSafeIntOrIntArray(entry.http_status, { allowNull: true })) {
          return rejectValidation("evidence_bad_check_http_status");
        }
        sanitizedCheck.http_status = Array.isArray(entry.http_status) ? [...entry.http_status] : entry.http_status;
      }
      failedChecks.push(sanitizedCheck);
    }
  }

  const counts = evidence.counts;
  if (
    counts.total !== evidence.checks.length ||
    counts.passed !== passedCount ||
    counts.failed !== failedCount ||
    !Number.isSafeInteger(counts.skipped) ||
    counts.skipped < 0 ||
    counts.passed + counts.failed + counts.skipped !== counts.total ||
    failedCount === 0
  ) {
    return rejectValidation("evidence_counts_mismatch_or_zero_failures");
  }

  const metrics = {
    schemaVersion: 1,
    repo: EXPECTED_REPO_FULL_NAME,
    workflowPath: EXPECTED_WORKFLOW_PATH,
    workflowName: EXPECTED_WORKFLOW_NAME,
    event: run.event,
    branch: run.head_branch,
    headSha: run.head_sha,
    runId,
    runAttempt,
    failedJob: "verify",
    failedStep: "Verify once",
    runtime: {
      os: evidence.env.os,
      node: evidence.env.node,
      go: evidence.env.go,
    },
    counts: {
      total: counts.total,
      passed: counts.passed,
      failed: counts.failed,
      skipped: counts.skipped,
    },
    failedChecks,
  };

  const checkValid = validateMetricsPayload(metrics);
  if (!checkValid.ok) {
    return rejectValidation(checkValid.reason);
  }

  const serialized = `${JSON.stringify(metrics, null, 2)}\n`;
  const digest = sha256Hex(serialized);
  mkdirSync(dirname(metricsOut), { recursive: true, mode: 0o700 });
  writeFileSync(metricsOut, serialized, { mode: 0o600 });

  writeGitHubOutput({ eligible: "true", metrics_sha256: digest });
  console.log(`validation_eligible=true failed_checks=${failedCount} metrics_sha256=${digest}`);
  appendStepSummary(
    [
      "## Secrex Trusted Failure Diagnosis — Validation Passed",
      "",
      `- Run: \`${runId}\` (attempt \`${runAttempt}\`) on \`${run.head_branch}\` (\`${run.head_sha}\`)`,
      `- Counts: total=\`${counts.total}\`, passed=\`${counts.passed}\`, failed=\`${counts.failed}\``,
      `- Sanitized metrics SHA-256: \`${digest}\``,
    ].join("\n"),
  );
}

function writeAdvisoryReports(reportDir, reportObj, apiKey) {
  mkdirSync(reportDir, { recursive: true, mode: 0o700 });
  let jsonText = `${JSON.stringify(reportObj, null, 2)}\n`;
  jsonText = scrubSecret(jsonText, apiKey);
  if (scanSecrets(jsonText).length > 0) {
    const fallback = {
      schemaVersion: 1,
      advisoryOnly: true,
      status: "redacted",
      reason: "output_sensitive_pattern_guard",
      openaiCalls: reportObj.openaiCalls ?? 0,
    };
    jsonText = `${JSON.stringify(fallback, null, 2)}\n`;
    reportObj = fallback;
  }

  const mdLines = [
    "# Secrex Advisory Failure Diagnosis",
    "",
    `- Advisory only: \`true\``,
    `- Status: \`${reportObj.status}\``,
    `- Reason: \`${reportObj.reason || "ok"}\``,
    `- OpenAI calls: \`${reportObj.openaiCalls ?? 0}\``,
  ];
  if (reportObj.runId && reportObj.headSha) {
    mdLines.push(`- Target run: \`${reportObj.runId}\` (attempt \`${reportObj.runAttempt}\`) @ \`${reportObj.headSha}\``);
  }
  if (reportObj.diagnosis?.summary) {
    mdLines.push("", "## Summary", "", reportObj.diagnosis.summary);
  }
  if (Array.isArray(reportObj.diagnosis?.likely_causes) && reportObj.diagnosis.likely_causes.length > 0) {
    mdLines.push("", "## Likely Causes", "");
    for (const c of reportObj.diagnosis.likely_causes.slice(0, 6)) {
      mdLines.push(`- ${c}`);
    }
  }
  if (Array.isArray(reportObj.diagnosis?.next_checks) && reportObj.diagnosis.next_checks.length > 0) {
    mdLines.push("", "## Suggested Next Checks", "");
    for (const n of reportObj.diagnosis.next_checks.slice(0, 6)) {
      mdLines.push(`- ${n}`);
    }
  }
  let mdText = `${mdLines.join("\n")}\n`;
  mdText = scrubSecret(mdText, apiKey);
  if (scanSecrets(mdText).length > 0) {
    mdText = "# Secrex Advisory Failure Diagnosis\n\n- Report suppressed by sensitive pattern guard.\n";
  }

  writeFileSync(join(reportDir, "diagnosis-report.json"), jsonText, { mode: 0o600 });
  writeFileSync(join(reportDir, "diagnosis-report.md"), mdText, { mode: 0o600 });
  appendStepSummary(mdText);
}

function sanitizeDiagnosisOutput(parsed) {
  const cleanLine = (val, maxLen) =>
    String(val ?? "")
      .replace(/[\r\n\t]+/g, " ")
      .replace(/[\x00-\x1f\x7f]/g, "")
      .trim()
      .slice(0, maxLen);

  const summary = cleanLine(parsed?.summary, 500);
  const likelyCauses = Array.isArray(parsed?.likely_causes)
    ? parsed.likely_causes.slice(0, 6).map((x) => cleanLine(x, 240)).filter(Boolean)
    : [];
  const nextChecks = Array.isArray(parsed?.next_checks)
    ? parsed.next_checks.slice(0, 6).map((x) => cleanLine(x, 240)).filter(Boolean)
    : [];
  if (!summary) return null;
  return { summary, likely_causes: likelyCauses, next_checks: nextChecks };
}

async function runAnalyze() {
  const metricsIn = process.env.METRICS_IN || "";
  const expectedSha = process.env.EXPECTED_METRICS_SHA256 || "";
  const reportDir = process.env.REPORT_DIR || "./diagnosis-out";
  const apiKey = (process.env.OPENAI_API_KEY || "").trim();
  const modelRaw = (process.env.OPENAI_MODEL || "gpt-4o-mini").trim();
  const model = OPENAI_MODEL_RE.test(modelRaw) ? modelRaw : "gpt-4o-mini";

  if (!metricsIn) {
    writeAdvisoryReports(reportDir, {
      schemaVersion: 1,
      advisoryOnly: true,
      status: "rejected",
      reason: "missing_metrics_input_path",
      openaiCalls: 0,
    }, apiKey);
    return;
  }

  let st;
  try {
    st = lstatSync(metricsIn);
  } catch {
    writeAdvisoryReports(reportDir, {
      schemaVersion: 1,
      advisoryOnly: true,
      status: "rejected",
      reason: "metrics_file_missing",
      openaiCalls: 0,
    }, apiKey);
    return;
  }

  if (st.isSymbolicLink() || !st.isFile() || st.size <= 0 || st.size > MAX_METRICS_BYTES) {
    writeAdvisoryReports(reportDir, {
      schemaVersion: 1,
      advisoryOnly: true,
      status: "rejected",
      reason: "metrics_file_unsafe_or_oversized",
      openaiCalls: 0,
    }, apiKey);
    return;
  }

  const rawBytes = readFileSync(metricsIn);
  const actualSha = sha256Hex(rawBytes);
  if (expectedSha) {
    if (!SHA256_RE.test(expectedSha) || actualSha !== expectedSha) {
      writeAdvisoryReports(reportDir, {
        schemaVersion: 1,
        advisoryOnly: true,
        status: "rejected",
        reason: "metrics_sha256_mismatch",
        openaiCalls: 0,
      }, apiKey);
      return;
    }
  }

  const rawText = rawBytes.toString("utf8");
  let metrics;
  try {
    metrics = JSON.parse(rawText);
  } catch {
    writeAdvisoryReports(reportDir, {
      schemaVersion: 1,
      advisoryOnly: true,
      status: "rejected",
      reason: "metrics_invalid_json",
      openaiCalls: 0,
    }, apiKey);
    return;
  }

  if (!checkJsonDepth(metrics)) {
    writeAdvisoryReports(reportDir, {
      schemaVersion: 1,
      advisoryOnly: true,
      status: "rejected",
      reason: "metrics_depth_exceeded",
      openaiCalls: 0,
    }, apiKey);
    return;
  }

  const validated = validateMetricsPayload(metrics);
  if (!validated.ok) {
    writeAdvisoryReports(reportDir, {
      schemaVersion: 1,
      advisoryOnly: true,
      status: "rejected",
      reason: validated.reason,
      openaiCalls: 0,
    }, apiKey);
    return;
  }

  if (!apiKey) {
    writeAdvisoryReports(reportDir, {
      schemaVersion: 1,
      advisoryOnly: true,
      status: "skipped",
      reason: "openai_api_key_absent",
      openaiCalls: 0,
      runId: metrics.runId,
      runAttempt: metrics.runAttempt,
      headSha: metrics.headSha,
      metricsSha256Prefix: actualSha.slice(0, 16),
    }, "");
    return;
  }

  // Single bounded HTTPS request, 30s timeout, strict max_tokens, 0 retries.
  const requestBody = JSON.stringify({
    model,
    temperature: 0.2,
    max_tokens: OPENAI_MAX_TOKENS,
    response_format: { type: "json_object" },
    messages: [
      {
        role: "system",
        content:
          "You are a CI failure diagnosis assistant for Secrex (Node.js encrypted one-time secret API server + Go CLI). " +
          "Analyze ONLY the provided sanitized numeric/enum failure metrics JSON. " +
          "Return strict JSON with keys: summary (string), likely_causes (array of concise strings), next_checks (array of concise strings). " +
          "Do not invent code snippets, URLs, or credentials.",
      },
      {
        role: "user",
        content: JSON.stringify(metrics),
      },
    ],
  });

  let response;
  try {
    response = await fetch("https://api.openai.com/v1/chat/completions", {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        Authorization: `Bearer ${apiKey}`,
      },
      body: requestBody,
      redirect: "error",
      signal: AbortSignal.timeout(OPENAI_TIMEOUT_MS),
    });
  } catch (err) {
    const isTimeout = err?.name === "TimeoutError" || err?.name === "AbortError";
    writeAdvisoryReports(reportDir, {
      schemaVersion: 1,
      advisoryOnly: true,
      status: isTimeout ? "timeout" : "network_error",
      reason: isTimeout ? "openai_request_timeout" : "openai_network_failure",
      openaiCalls: 1,
      runId: metrics.runId,
      runAttempt: metrics.runAttempt,
      headSha: metrics.headSha,
      metricsSha256Prefix: actualSha.slice(0, 16),
    }, apiKey);
    return;
  }

  if (!response.ok) {
    writeAdvisoryReports(reportDir, {
      schemaVersion: 1,
      advisoryOnly: true,
      status: "service_error",
      reason: `openai_http_${response.status}`,
      openaiCalls: 1,
      runId: metrics.runId,
      runAttempt: metrics.runAttempt,
      headSha: metrics.headSha,
      metricsSha256Prefix: actualSha.slice(0, 16),
    }, apiKey);
    return;
  }

  let data;
  try {
    const buf = await readResponseBuffer(response, 128 * 1024);
    data = JSON.parse(buf.toString("utf8"));
  } catch {
    writeAdvisoryReports(reportDir, {
      schemaVersion: 1,
      advisoryOnly: true,
      status: "invalid_response",
      reason: "openai_response_parse_error",
      openaiCalls: 1,
      runId: metrics.runId,
      runAttempt: metrics.runAttempt,
      headSha: metrics.headSha,
      metricsSha256Prefix: actualSha.slice(0, 16),
    }, apiKey);
    return;
  }

  const content = data?.choices?.[0]?.message?.content;
  let parsedDiagnosis = null;
  if (typeof content === "string") {
    try {
      parsedDiagnosis = sanitizeDiagnosisOutput(JSON.parse(content));
    } catch {
      parsedDiagnosis = null;
    }
  }

  if (!parsedDiagnosis) {
    writeAdvisoryReports(reportDir, {
      schemaVersion: 1,
      advisoryOnly: true,
      status: "invalid_response",
      reason: "openai_unstructured_diagnosis",
      openaiCalls: 1,
      runId: metrics.runId,
      runAttempt: metrics.runAttempt,
      headSha: metrics.headSha,
      metricsSha256Prefix: actualSha.slice(0, 16),
    }, apiKey);
    return;
  }

  writeAdvisoryReports(reportDir, {
    schemaVersion: 1,
    advisoryOnly: true,
    status: "ok",
    reason: "advisory_generated",
    model,
    openaiCalls: 1,
    runId: metrics.runId,
    runAttempt: metrics.runAttempt,
    headSha: metrics.headSha,
    metricsSha256Prefix: actualSha.slice(0, 16),
    diagnosis: parsedDiagnosis,
  }, apiKey);
}

const mode = process.argv[2];
if (mode === "validate") {
  runValidate().catch(() => rejectValidation("unexpected_validation_error"));
} else if (mode === "analyze") {
  runAnalyze().catch(() => {
    const reportDir = process.env.REPORT_DIR || "./diagnosis-out";
    writeAdvisoryReports(reportDir, {
      schemaVersion: 1,
      advisoryOnly: true,
      status: "error",
      reason: "unexpected_analysis_error",
      openaiCalls: 0,
    }, process.env.OPENAI_API_KEY || "");
  });
} else {
  console.error("Usage: node .github/scripts/secrex-trusted-diagnosis.mjs <validate|analyze>");
  process.exit(2);
}

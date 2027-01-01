// Anonymous install ping collector. D1 holds only the payload fields plus the
// day first and last seen. The source address is used for the in-memory rate
// limit and is never written or logged.
const DEFAULTS = { MAX_BODY_BYTES: 512, RATE_PER_MINUTE: 10, MAX_NEW_IDS_PER_DAY: 500 };
const MAX_SOURCES = 10000;

// The allowlist: exactly these fields, each matching its format.
const RULES = {
  instance_id: /^[0-9a-f]{32}$/,
  event: /^(install|upgrade|heartbeat|uninstall)$/,
  version: /^v?\d{1,4}\.\d{1,4}\.\d{1,4}(-(alpha|beta|rc)(\.\d{1,4})?)?$/,
  os: /^(linux|darwin|windows|freebsd)$/,
  arch: /^(amd64|arm64|arm|386|riscv64|unknown)$/,
  install_method: /^(script|container|binary)$/,
};

function limit(env, name) {
  const n = Number(env[name]);
  return Number.isInteger(n) && n > 0 ? n : DEFAULTS[name];
}

// Per isolate, so a soft limit: the daily cap on new ids is the hard one.
let minute = 0;
const hits = new Map();

function rateLimited(source, max, now) {
  const current = Math.floor(now / 60000);
  if (current !== minute) {
    minute = current;
    hits.clear();
  }
  const count = (hits.get(source) ?? 0) + 1;
  if (count === 1 && hits.size >= MAX_SOURCES) return true;
  hits.set(source, count);
  return count > max;
}

// Reads at most max bytes; null when the body is larger, whatever it declares.
async function readCapped(request, max) {
  if (Number(request.headers.get("Content-Length")) > max) return null;
  if (!request.body) return "";
  const reader = request.body.getReader();
  const decoder = new TextDecoder();
  let size = 0;
  let text = "";
  for (;;) {
    const { done, value } = await reader.read();
    if (done) return text + decoder.decode();
    size += value.byteLength;
    if (size > max) {
      await reader.cancel();
      return null;
    }
    text += decoder.decode(value, { stream: true });
  }
}

export function parsePing(text) {
  let body;
  try {
    body = JSON.parse(text);
  } catch {
    return null;
  }
  if (!body || typeof body !== "object" || Array.isArray(body)) return null;
  const keys = Object.keys(RULES);
  if (Object.keys(body).length !== keys.length) return null;
  const valid = keys.every((k) => Object.hasOwn(body, k) && typeof body[k] === "string" && RULES[k].test(body[k]));
  return valid ? body : null;
}

const UPDATE = `UPDATE instances
  SET last_event = ?, version = ?, os = ?, arch = ?, install_method = ?, last_seen = ?
  WHERE instance_id = ?`;

// One statement, so concurrent requests cannot pass the daily cap together.
const INSERT = `INSERT INTO instances
  (instance_id, last_event, version, os, arch, install_method, first_seen, last_seen)
  SELECT ?, ?, ?, ?, ?, ?, ?, ?
  WHERE (SELECT COUNT(*) FROM instances WHERE first_seen = ?) < ?
  ON CONFLICT(instance_id) DO NOTHING`;

async function store(env, p, day) {
  const fields = [p.event, p.version, p.os, p.arch, p.install_method];
  const updated = await env.DB.prepare(UPDATE).bind(...fields, day, p.instance_id).run();
  // An uninstall for an id never seen is not worth a row.
  if (updated.meta.changes > 0 || p.event === "uninstall") return true;
  const inserted = await env.DB.prepare(INSERT)
    .bind(p.instance_id, ...fields, day, day, day, limit(env, "MAX_NEW_IDS_PER_DAY"))
    .run();
  return inserted.meta.changes > 0;
}

function reply(status) {
  return new Response(null, { status });
}

export default {
  async fetch(request, env) {
    if (request.method !== "POST") return reply(405);
    const source = request.headers.get("CF-Connecting-IP") ?? "unknown";
    if (rateLimited(source, limit(env, "RATE_PER_MINUTE"), Date.now())) return reply(429);
    if (!request.headers.get("Content-Type")?.startsWith("application/json")) return reply(415);
    const text = await readCapped(request, limit(env, "MAX_BODY_BYTES"));
    if (text === null) return reply(413);
    const ping = parsePing(text);
    if (!ping) return reply(400);
    const stored = await store(env, ping, new Date().toISOString().slice(0, 10));
    return reply(stored ? 204 : 429);
  },
};

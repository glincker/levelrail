// Run: node --test deploy/telemetry-collector/worker.test.mjs (Node 22.13 or newer)
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { DatabaseSync } from "node:sqlite";
import { test } from "node:test";
import worker from "./worker.js";

const sql = (name) => readFileSync(new URL(name, import.meta.url), "utf8");

const ping = {
  instance_id: "0123456789abcdef0123456789abcdef",
  event: "heartbeat",
  version: "v1.2.3",
  os: "linux",
  arch: "amd64",
  install_method: "script",
};
const id = (n) => String(n).padStart(32, "0");

function database() {
  const db = new DatabaseSync(":memory:");
  db.exec(sql("./schema.sql"));
  const DB = {
    prepare: (query) => ({
      bind: (...args) => ({ run: async () => ({ meta: { changes: Number(db.prepare(query).run(...args).changes) } }) }),
    }),
  };
  const rows = () => db.prepare("SELECT * FROM instances ORDER BY instance_id").all().map((r) => ({ ...r }));
  return { db, DB, rows };
}

// Each call gets its own source address unless one is given, so that the rate
// limit only applies where a test asks for it.
let sources = 0;
async function post(env, body, { source = `198.51.100.${++sources}`, type = "application/json", raw } = {}) {
  const request = new Request("https://ping.example.test/", {
    method: "POST",
    headers: { "CF-Connecting-IP": source, "Content-Type": type },
    body: raw ?? JSON.stringify(body),
  });
  return (await worker.fetch(request, env)).status;
}

test("stores the payload fields and no source address", async () => {
  const { DB, rows } = database();
  assert.equal(await post({ DB }, ping, { source: "203.0.113.9" }), 204);
  assert.equal(await post({ DB }, { ...ping, event: "upgrade", version: "v1.3.0-beta.1" }), 204);
  const [row, ...rest] = rows();
  assert.equal(rest.length, 0);
  assert.equal(row.version, "v1.3.0-beta.1");
  assert.equal(row.last_event, "upgrade");
  assert.ok(!JSON.stringify(row).includes("203.0.113.9"));
});

test("rejects anything outside the allowlist and formats", async () => {
  const { DB, rows } = database();
  const { os: _os, ...missing } = ping;
  const bad = [
    { ...ping, hostname: "box" },
    missing,
    { ...ping, version: "dev" },
    { ...ping, version: "v1.2.3-<script>" },
    { ...ping, os: "plan9" },
    { ...ping, arch: "mips" },
    { ...ping, instance_id: "x" },
    { ...ping, event: 1 },
    [ping],
    null,
  ];
  for (const body of bad) assert.equal(await post({ DB }, body), 400, JSON.stringify(body));
  assert.equal(await post({ DB }, ping, { type: "text/plain" }), 415);
  assert.equal(rows().length, 0);
});

test("caps the body size", async () => {
  const { DB } = database();
  assert.equal(await post({ DB }, null, { raw: " ".repeat(513) }), 413);
  assert.equal(await post({ DB, MAX_BODY_BYTES: "64" }, ping), 413);
});

test("limits requests per source", async () => {
  const { DB } = database();
  const env = { DB, RATE_PER_MINUTE: "2" };
  const from = { source: "192.0.2.7" };
  assert.deepEqual([await post(env, ping, from), await post(env, ping, from), await post(env, ping, from)], [204, 204, 429]);
  assert.equal(await post(env, ping), 204);
});

test("caps new ids per day without blocking known ones", async () => {
  const { DB, rows } = database();
  const env = { DB, MAX_NEW_IDS_PER_DAY: "2" };
  assert.equal(await post(env, { ...ping, instance_id: id(1) }), 204);
  assert.equal(await post(env, { ...ping, instance_id: id(2) }), 204);
  assert.equal(await post(env, { ...ping, instance_id: id(3) }), 429);
  assert.equal(await post(env, { ...ping, instance_id: id(1), event: "uninstall" }), 204);
  assert.equal(await post(env, { ...ping, instance_id: id(4), event: "uninstall" }), 204);
  assert.equal(rows().length, 2);
});

test("reports active control planes by version", async () => {
  const { db, DB } = database();
  await post({ DB }, { ...ping, instance_id: id(1) });
  await post({ DB }, { ...ping, instance_id: id(2) });
  await post({ DB }, { ...ping, instance_id: id(3), version: "v1.1.0" });
  await post({ DB }, { ...ping, instance_id: id(3), version: "v1.1.0", event: "uninstall" });
  await post({ DB }, { ...ping, instance_id: id(4), version: "v1.1.0" });
  db.prepare("UPDATE instances SET last_seen = date('now', '-30 day') WHERE instance_id = ?").run(id(4));
  const report = db.prepare(sql("./report.sql")).all().map((r) => ({ ...r }));
  assert.deepEqual(report, [
    { version: "(all)", control_planes: 2 },
    { version: "v1.2.3", control_planes: 2 },
  ]);
});

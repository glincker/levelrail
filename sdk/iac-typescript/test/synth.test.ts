import assert from "node:assert/strict";
import { mkdtempSync, readFileSync, readdirSync, statSync, symlinkSync, mkdirSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { test } from "node:test";
import { fileURLToPath } from "node:url";
import { app, db, project, raw, secret, synth } from "../src/index.ts";
import { cases } from "./fixtures.ts";

const golden = join(dirname(fileURLToPath(import.meta.url)), "golden");

function tree(dir: string, base = dir): Record<string, string> {
  const out: Record<string, string> = {};
  for (const e of readdirSync(dir)) {
    const p = join(dir, e);
    if (statSync(p).isDirectory()) Object.assign(out, tree(p, base));
    else out[p.slice(base.length + 1)] = readFileSync(p, "utf8");
  }
  return out;
}

for (const [name, build] of Object.entries(cases)) {
  test(`golden ${name} and byte-stable re-synth`, () => {
    const a = mkdtempSync(join(tmpdir(), "iac-a-"));
    const b = mkdtempSync(join(tmpdir(), "iac-b-"));
    synth(a, build());
    synth(b, build().reverse());
    assert.deepEqual(tree(a), tree(b));
    if (process.env.UPDATE_GOLDEN === "1") synth(join(golden, name), build());
    assert.deepEqual(tree(a), tree(join(golden, name)));
  });
}

test("secret literal is refused without echoing the value", () => {
  assert.throws(() => app("x").env({ API_TOKEN: "super-value-123" }), (e: Error) => e.message.includes("API_TOKEN") && !e.message.includes("super-value-123"));
  assert.throws(() => app("x").env({ NOTE: "ghp_abcdefghijklmnop" }), /looks like a secret/);
  assert.doesNotThrow(() => app("x").env({ API_TOKEN: secret("API_TOKEN") }));
});

test("names, engines, versions and mixed sources are validated", () => {
  assert.throws(() => project("../evil"), /must match/);
  assert.throws(() => db("d", { engine: "postgres", version: "" }), /explicit version/);
  assert.throws(() => app("a").image("x").compose("c.yaml"), /both image and compose/);
  assert.throws(() => app("a").toDocument(), /needs image/);
  assert.throws(() => synth(mkdtempSync(join(tmpdir(), "iac-")), [project("p"), project("p")]), /duplicate/);
});

test("symlinked output directory is refused", () => {
  const base = mkdtempSync(join(tmpdir(), "iac-sym-"));
  mkdirSync(join(base, "real"));
  symlinkSync(join(base, "real"), join(base, "link"));
  assert.throws(() => synth(join(base, "link"), [project("p")]), /symlink/);
});

test("undeclared references warn instead of failing", () => {
  const dir = mkdtempSync(join(tmpdir(), "iac-w-"));
  const r = synth(dir, [app("a").in("ghost").image("x:1").db("missing-db"), raw("Tag", "t")]);
  assert.equal(r.warnings.length, 2);
});

test("limits come from the environment", () => {
  process.env.LEVELRAIL_IAC_SYNTH_MAX_FILES = "1";
  try {
    assert.throws(() => synth(mkdtempSync(join(tmpdir(), "iac-l-")), [project("a"), project("b")]), /MAX_FILES/);
  } finally {
    delete process.env.LEVELRAIL_IAC_SYNTH_MAX_FILES;
  }
});

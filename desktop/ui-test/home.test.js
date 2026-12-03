// Run with: node --test desktop/ui-test/home.test.js
const test = require("node:test");
const assert = require("node:assert");
const { home } = require("../ui/home.js");

const base = { cli_found: true, vm: { state: "not_set_up" }, dev: { state: "stopped" }, lima: null, disk_warning: null, welcome: null, vm_account_file: false, vm_needs_account: null, vm_problem: null, free_gib: 120, min_free_gib: 10 };
const report = (over) => ({ ...base, ...over });
const running = { state: "running", url: "http://levelrail.localhost:8090" };
const held = { code: "address_lost", fix: "restart", message: "A restart repairs it.", detail: "the VM is not holding [::1]:8080. Run `levelrail-cli vm stop`" };
const model = (over) => ({ report: report(), now: 65000, ...over });
const card = (over) => home(model(over));

const STATES = {
  not_set_up: [{}, "setup"],
  stopped: [{ report: report({ vm: { state: "stopped" } }) }, "start"],
  no_account: [{ report: report({ vm: running, vm_needs_account: true }) }, "open"],
  auto_account: [{ report: report({ vm: running, vm_needs_account: false, vm_account_file: true }) }, "open"],
  running: [{ report: report({ vm: running, vm_needs_account: false }) }, "open"],
  needs_restart: [{ report: report({ vm: { state: "error", detail: held.detail }, vm_problem: held }) }, "fix"],
  restart_failed: [{ report: report({ vm: { state: "error" }, vm_problem: held }), fixTried: true }, "fix"],
  conflict: [{ report: report({ vm: { state: "stopped" } }), conflict: { roles: [] } }, "use_free"],
  "failed:network": [{ failure: { action: "setup", problem: { code: "network", fix: "retry", message: "m", detail: "curl: x" } } }, "setup"],
  unsafe: [{ failure: { action: "check", problem: { code: "x", fix: "stop", message: "m", detail: "d" } } }, "stop"],
  unsupported: [{ report: report({ vm: { state: "unavailable" }, vm_problem: { code: "unsupported_mac", fix: "retry", message: "m", detail: "d" } }) }, "connect"],
  helper_missing: [{ report: report({ vm: { state: "unavailable" }, lima: { version: "2", bytes: 1048576 }, vm_problem: { code: "missing_helper", fix: "retry", message: "m", detail: "d" } }) }, "helper"],
};

for (const [key, [over, action]] of Object.entries(STATES)) {
  test(`${key} has one primary action`, () => {
    const c = card(over);
    assert.strictEqual(c.key, key);
    assert.strictEqual(c.primary.action, action);
    assert.ok(!c.secondary.some((a) => a.action === action && a.label === c.primary.label));
  });
}

test("default text carries no jargon", () => {
  const jargon = /\b(VM|IPv6|binary|control plane|levelrail-cli|ports?)\b|::1|:\d{4}/i;
  for (const [over] of Object.values(STATES)) {
    const c = card(over);
    const shown = [c.status, c.title, c.body, c.warning, ...c.facts.flat(), ...c.secondary.map((a) => a.label), c.primary.label].join(" ");
    assert.doesNotMatch(shown, jargon, c.key);
  }
});

test("technical text stays in details", () => {
  assert.match(card(STATES.needs_restart[0]).details, /levelrail-cli vm stop/);
});

test("a held back link is never a dead end", () => {
  for (const over of [STATES.needs_restart[0], STATES.restart_failed[0], { failure: { action: "open", problem: held } }, { failure: { action: "fix", problem: held } }]) {
    assert.strictEqual(card(over).primary.action, "fix");
  }
});

test("set up lists time, download and disk, and asks twice on a full disk", () => {
  const terms = card({}).facts.map((f) => f[0]);
  for (const term of ["What happens", "Time", "Download", "Disk space"]) assert.ok(terms.includes(term));
  const full = report({ disk_warning: "low", free_gib: 3 });
  assert.strictEqual(card({ report: full }).primary.label, "Set up Levelrail on this Mac");
  assert.strictEqual(card({ report: full, confirmDisk: true }).primary.label, "Set up anyway");
});

test("progress names steps and shows real amounts and elapsed time", () => {
  const c = card({ busy: { kind: "setup", helper: true, phase: "vm", since: 0, progress: { step: 2, steps: 4, done: 50 * 1048576, total: 200 * 1048576, label: "x" } } });
  assert.deepStrictEqual(c.steps.map((s) => s.state), ["done", "done", "current", "todo", "todo"]);
  assert.strictEqual(c.progress.text, "50 MB of 200 MB (25%)");
  assert.strictEqual(c.elapsed, "Time so far: 1:05");
  assert.strictEqual(c.primary, null);
});

test("a developer instance in use takes the card only when the built in one is absent", () => {
  assert.strictEqual(card({ report: report({ dev: running }) }).key, "running");
  assert.strictEqual(card({ report: report({ vm: { state: "stopped" }, dev: running }) }).key, "stopped");
});

test("work in progress elsewhere offers nothing that could interrupt it", () => {
  for (const operation of ["init", "start", "stop", "ports", "upgrade", "something"]) {
    const busy = report({ vm: { state: "busy", operation, since: "1970-01-01T00:00:00Z" } });
    for (const extra of [{}, { failure: { action: "start", problem: held } }, { conflict: { roles: [] } }, { fixTried: true }]) {
      const c = card({ report: busy, ...extra });
      assert.strictEqual(c.key, `busy:${operation}`);
      assert.strictEqual(c.primary, null);
      assert.deepStrictEqual(c.secondary, []);
      assert.ok(c.progress);
      assert.strictEqual(c.elapsed, "Time so far: 1:05");
    }
  }
});

test("an unfinished setup is resumed, then offered again with a confirmation", () => {
  const stopped = (vm_setup) => report({ vm: { state: "stopped" }, vm_setup });
  assert.strictEqual(card({ report: stopped({ recreate_advised: false }) }).primary.action, "start");
  assert.strictEqual(card({ report: stopped({ recreate_advised: true }) }).primary.action, "recreate_ask");
  assert.strictEqual(card({ report: stopped({ recreate_advised: true }), confirmRecreate: true }).primary.action, "recreate");
  const failure = { action: "setup", problem: { code: "setup_unfinished", fix: "retry", message: "m", detail: "d" } };
  assert.strictEqual(card({ report: stopped({ recreate_advised: false }), failure }).primary.action, "start");
  assert.strictEqual(card({ failure: { action: "start", problem: { code: "setup_stuck", fix: "recreate", message: "m", detail: "d" } } }).primary.action, "recreate_ask");
});

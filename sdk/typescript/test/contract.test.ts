import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import { Levelrail, LevelrailApiError } from "../src/index.ts";
import { fakeServer, json } from "./helpers.ts";

interface Fixture {
  error: { status: number; body: Record<string, unknown> };
  pages: { items: unknown[]; next_cursor: string }[];
  idempotency_key: string;
  rate_limit: { status: number; retry_after_seconds: number; body: Record<string, unknown> };
}

const fx = JSON.parse(readFileSync(new URL("../../fixtures/contract.json", import.meta.url), "utf8")) as Fixture;
const fast = { retryBaseMs: 1, retryMaxMs: 5000 };

test("contract: decodes the typed error", async () => {
  const s = await fakeServer((_r, res) => json(res, fx.error.status, fx.error.body));
  try {
    const lr = new Levelrail({ baseUrl: s.baseUrl, token: "t", ...fast });
    await assert.rejects(lr.apps.listApps(), (err: unknown) => {
      assert.ok(err instanceof LevelrailApiError);
      assert.equal(err.status, fx.error.status);
      assert.equal(err.code, "app_name_taken");
      assert.equal(err.requestId, "req-contract-1");
      assert.deepEqual(err.fix, { id: "fix.rename_app" });
      return true;
    });
  } finally {
    await s.close();
  }
});

test("contract: paginates both pages", async () => {
  const size = fx.pages[0]?.items.length ?? 1;
  const s = await fakeServer((r, res) => {
    const offset = Number(new URL(r.url, "http://x").searchParams.get("offset") ?? "0");
    json(res, 200, offset === 0 ? fx.pages[0]?.items : fx.pages[1]?.items);
  });
  try {
    const lr = new Levelrail({ baseUrl: s.baseUrl, token: "t", ...fast });
    const got = await lr.listAll("handleListApps", undefined, { pageSize: size });
    assert.deepEqual(got, [...(fx.pages[0]?.items ?? []), ...(fx.pages[1]?.items ?? [])]);
  } finally {
    await s.close();
  }
});

test("contract: replays the same Idempotency-Key on retry", async () => {
  const s = await fakeServer((_r, res, n) => (n === 1 ? json(res, 503, { error: "busy" }) : json(res, 201, { name: "web" })));
  try {
    const lr = new Levelrail({ baseUrl: s.baseUrl, token: "t", maxRetries: 2, ...fast });
    await lr.apps.createApp({ body: { name: "web", image: "nginx" } }, { idempotencyKey: fx.idempotency_key });
    assert.equal(s.seen.length, 2);
    assert.deepEqual(s.seen.map((x) => x.headers["idempotency-key"]), [fx.idempotency_key, fx.idempotency_key]);
  } finally {
    await s.close();
  }
});

test("contract: retries a 429 after Retry-After", async () => {
  const rl = fx.rate_limit;
  const s = await fakeServer((_r, res, n) =>
    n === 1 ? json(res, rl.status, rl.body, { "retry-after": String(rl.retry_after_seconds) }) : json(res, 200, [{ name: "a" }]),
  );
  try {
    const lr = new Levelrail({ baseUrl: s.baseUrl, token: "t", maxRetries: 2, ...fast });
    const start = Date.now();
    await lr.apps.listApps();
    assert.equal(s.seen.length, 2);
    assert.ok(Date.now() - start >= rl.retry_after_seconds * 1000 - 50);
  } finally {
    await s.close();
  }
});

import assert from "node:assert/strict";
import { test } from "node:test";
import { DeployError, DeployTimeoutError, EventType, Levelrail } from "../src/index.ts";
import { fakeServer, json } from "./helpers.ts";

const server = (outcome: string) =>
  fakeServer((r, res) => {
    if (r.url.endsWith("/logs")) {
      res.writeHead(200, { "content-type": "text/event-stream" });
      res.write(': connected\n\ndata: {"line":"building","stream":"stdout"}\n\n');
      return;
    }
    json(res, 200, { id: "d1", outcome, failure: { cause: "boom" } });
  });

async function withClient(outcome: string, run: (lr: Levelrail) => Promise<void>) {
  const s = await server(outcome);
  try {
    await run(new Levelrail({ baseUrl: s.baseUrl, token: "t" }));
  } finally {
    await s.close();
  }
}

test("waitForDeploy returns, fails with the reason, or times out", async () => {
  await withClient("healthy", async (lr) => assert.equal((await lr.waitForDeploy("web")).id, "d1"));
  await withClient("failed", (lr) => assert.rejects(lr.waitForDeploy("web"), (e: DeployError) => e.reason === "boom"));
  await withClient("in_progress", (lr) => assert.rejects(lr.waitForDeploy("web", "latest", { timeoutMs: 40, intervalMs: 5 }), DeployTimeoutError));
});

test("followDeployLog ends once the deploy is finished and quiet", async () => {
  await withClient("healthy", async (lr) => {
    const lines: string[] = [];
    for await (const l of lr.followDeployLog("web", "latest", { quietMs: 40 })) lines.push(l.line);
    assert.deepEqual(lines, ["building"]);
  });
  assert.equal(EventType.AppsDeploy, "apps.deploy");
});

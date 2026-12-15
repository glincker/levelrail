// Branches on typed error codes. Run: node --experimental-strip-types examples/handle_errors.ts
import { ErrorCode, isErrorCode, LevelrailNetworkError } from "../src/index.ts";
import { newClient } from "./client.ts";

const lr = newClient();
try {
  await lr.apps.listApps({ query: { limit: 50 } });
  process.stdout.write("ok\n");
} catch (err) {
  if (isErrorCode(err, ErrorCode.step_up_required)) {
    process.stdout.write("ask the user for a fresh step-up proof, then retry\n");
  } else if (isErrorCode(err, ErrorCode.not_found)) {
    process.stdout.write("the resource does not exist\n");
  } else if (isErrorCode(err, ErrorCode.rate_limited)) {
    await new Promise((r) => setTimeout(r, err.retryAfterMs ?? 1000));
    process.stdout.write("slowed down, retry the call\n");
  } else if (err instanceof LevelrailNetworkError) {
    process.stdout.write(`could not reach the control plane: ${err.message}\n`);
  } else {
    throw err;
  }
}

// Streams change nudges over SSE until the server closes it.
// Reconnect and refetch state afterwards. Run: node --experimental-strip-types examples/stream_changes.ts
import { newClient } from "./client.ts";

const lr = newClient();
const ctl = new AbortController();
process.once("SIGINT", () => ctl.abort());
for await (const ev of lr.call("handleChangesStream", undefined, { signal: ctl.signal })) {
  process.stdout.write(`${ev.event}: ${JSON.stringify(ev.data)}\n`);
}

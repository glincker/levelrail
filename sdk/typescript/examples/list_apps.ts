// Run from sdk/typescript with Node 22.6 or newer:
//   node --experimental-strip-types examples/list_apps.ts
import { newClient } from "./client.ts";

const lr = newClient();
const apps = await lr.apps.listApps({ query: { limit: 50 } });
process.stdout.write(`${JSON.stringify(apps, null, 2)}\n`);

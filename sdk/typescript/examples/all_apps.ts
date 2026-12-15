// Walks every page of apps. Run: node --experimental-strip-types examples/all_apps.ts
import { newClient } from "./client.ts";

const lr = newClient();
let count = 0;
for await (const app of lr.paginate("handleListApps", undefined, { pageSize: 100 })) {
  const name = (app as { name?: string }).name ?? "unnamed";
  process.stdout.write(`${name}\n`);
  count++;
}
process.stdout.write(`${count} apps\n`);

import { Levelrail } from "../src/index.ts";

// LEVELRAIL_URL and LEVELRAIL_TOKEN come from the environment, never from source.
export function newClient(): Levelrail {
  const baseUrl = process.env.LEVELRAIL_URL;
  if (!baseUrl) throw new Error("set LEVELRAIL_URL");
  return new Levelrail({ baseUrl, token: process.env.LEVELRAIL_TOKEN });
}

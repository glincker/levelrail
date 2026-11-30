import { NAME_PATTERN } from "./generated/schema.ts";
import type { Json } from "./yaml.ts";

const nameRe = new RegExp(NAME_PATTERN);
const SENSITIVE_NAME = /(secret|passw(or)?d|token|api[_-]?key|private[_-]?key|credential|auth)/i;
const TOKEN_SHAPE = /^(gh[pousr]_|github_pat_|sk-|sk_live_|xox[bap]-|AKIA|-----BEGIN )/;
const PLACEHOLDER = /^\$\{\{\s*(env|secrets)\.[A-Za-z_][A-Za-z0-9_]*\s*\}\}$/;

export function checkName(kind: string, name: string): void {
  if (!nameRe.test(name)) throw new Error(`iac: ${kind} name ${JSON.stringify(name)} must match ${NAME_PATTERN}`);
}

// Names the key, never the value, so the error is safe to log.
export function checkEnvLiteral(key: string, value: Json): void {
  if (typeof value !== "string") return;
  if (PLACEHOLDER.test(value.trim())) return;
  if (value === "" || ["true", "false", "0", "1", "yes", "no"].includes(value.toLowerCase())) return;
  if (SENSITIVE_NAME.test(key) || TOKEN_SHAPE.test(value)) {
    throw new Error(`iac: env ${key} looks like a secret; use secret(${JSON.stringify(key)}) or input(...) instead of a literal`);
  }
}

export function limit(envName: string, fallback: number): number {
  const raw = process.env[envName];
  if (raw === undefined || raw === "") return fallback;
  const n = Number(raw);
  if (!Number.isInteger(n) || n < 1) throw new Error(`iac: ${envName} must be a positive integer`);
  return n;
}

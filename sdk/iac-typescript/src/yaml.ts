// Minimal deterministic YAML writer: sorted keys, no anchors, no timestamps.
export type Json = string | number | boolean | Json[] | { [key: string]: Json };

const PLAIN = /^[A-Za-z_][A-Za-z0-9_./-]*$/;
const RESERVED = new Set(["true", "false", "yes", "no", "on", "off", "null", "y", "n"]);

export function scalar(s: string): string {
  if (PLAIN.test(s) && !RESERVED.has(s.toLowerCase())) return s;
  return JSON.stringify(s);
}

function isEmpty(v: Json): boolean {
  return Array.isArray(v) ? v.length === 0 : typeof v === "object" && Object.keys(v).length === 0;
}

function inline(v: Json): string {
  if (typeof v === "string") return scalar(v);
  if (typeof v === "boolean") return String(v);
  if (typeof v === "number") {
    if (!Number.isFinite(v)) throw new Error("iac: numbers must be finite");
    return String(v);
  }
  return Array.isArray(v) ? "[]" : "{}";
}

function block(v: Json, indent: number, out: string[]): void {
  const pad = " ".repeat(indent);
  if (Array.isArray(v)) {
    for (const item of v) {
      if (typeof item === "object" && !isEmpty(item)) {
        const sub: string[] = [];
        block(item, indent + 2, sub);
        sub[0] = pad + "- " + (sub[0] ?? "").slice(indent + 2);
        out.push(...sub);
      } else {
        out.push(`${pad}- ${inline(item)}`);
      }
    }
    return;
  }
  if (typeof v === "object") {
    for (const key of Object.keys(v).sort()) {
      const val = v[key] as Json;
      if (typeof val === "object" && !isEmpty(val)) {
        out.push(`${pad}${scalar(key)}:`);
        block(val, indent + 2, out);
      } else {
        out.push(`${pad}${scalar(key)}: ${inline(val)}`);
      }
    }
    return;
  }
  out.push(pad + inline(v));
}

// The envelope keeps its conventional order; everything under it is sorted.
export function emitDocument(doc: { version: 1; kind: string; metadata: Json; spec?: Json }): string {
  const out: string[] = [`version: ${doc.version}`, `kind: ${scalar(doc.kind)}`];
  const rest: { [key: string]: Json } = { metadata: doc.metadata };
  if (doc.spec !== undefined) rest.spec = doc.spec;
  for (const key of ["metadata", "spec"]) {
    const val = rest[key];
    if (val === undefined) continue;
    if (typeof val === "object" && !isEmpty(val)) {
      out.push(`${key}:`);
      block(val, 2, out);
    } else {
      out.push(`${key}: ${inline(val)}`);
    }
  }
  return out.join("\n") + "\n";
}

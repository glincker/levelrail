#!/usr/bin/env node
// Lists dashboard components and hooks no route can reach. Tests do not count
// as a use. Informational: always exits 0.
import { existsSync, readdirSync, readFileSync, statSync } from "node:fs";
import { dirname, join, relative, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const src = resolve(dirname(fileURLToPath(import.meta.url)), "../web/src");
const SOURCE = /\.(ts|tsx)$/;
const SKIP =
  /(\.test\.|\.spec\.|\.d\.ts$|routeTree\.gen|\/test\/|\/__tests__\/|[tT]est(Utils|Kit|Providers|Api|Schema|-helpers)|Allowlist|\/testKit)/;
const IMPORT =
  /(?:\bfrom\s*|\bimport\s*\(\s*|\bimport\s+|\bnew URL\(\s*)['"]([^'"]+)['"]/g;

function walk(dir) {
  return readdirSync(dir, { withFileTypes: true }).flatMap((e) => {
    const path = join(dir, e.name);
    if (e.isDirectory()) return walk(path);
    return SOURCE.test(path) && !SKIP.test(path) ? [path] : [];
  });
}

function resolveImport(from, spec) {
  let base;
  if (spec.startsWith("@/")) base = join(src, spec.slice(2));
  else if (spec.startsWith(".")) base = resolve(dirname(from), spec);
  else return undefined;
  return [
    base,
    `${base}.ts`,
    `${base}.tsx`,
    join(base, "index.ts"),
    join(base, "index.tsx"),
  ].find((p) => existsSync(p) && statSync(p).isFile());
}

const files = walk(src);
const text = new Map(files.map((f) => [f, readFileSync(f, "utf8")]));
const queue = files.filter((f) =>
  /^(main\.tsx$|routes\/)/.test(relative(src, f)),
);
const seen = new Set(queue);

while (queue.length > 0) {
  const file = queue.pop();
  for (const [, spec] of text.get(file).matchAll(IMPORT)) {
    const next = resolveImport(file, spec);
    if (next && text.has(next) && !seen.has(next)) {
      seen.add(next);
      queue.push(next);
    }
  }
}

const unreachable = files
  .map((f) => relative(src, f))
  .filter((f) => /^(components|hooks)\//.test(f) && !seen.has(join(src, f)))
  .sort();

const unusedHooks = [];
for (const file of files) {
  if (!/^(hooks|queries)\//.test(relative(src, file))) continue;
  for (const [, name] of text
    .get(file)
    .matchAll(/^export (?:function|const) (use[A-Z]\w*)/gm)) {
    const word = new RegExp(`\\b${name}\\b`, "g");
    const usedHere = text.get(file).match(word).length > 1;
    const usedElsewhere = [...seen].some(
      (f) => f !== file && text.get(f).match(word),
    );
    if (!usedHere && !usedElsewhere) {
      unusedHooks.push(`${relative(src, file)}: ${name}`);
    }
  }
}

const section = (title, rows) =>
  `${title} (${rows.length})\n${rows.map((r) => `  ${r}`).join("\n")}\n`;
process.stdout.write(
  section("Unreachable components and hook files", unreachable),
);
process.stdout.write(section("Unused exported hooks", unusedHooks.sort()));

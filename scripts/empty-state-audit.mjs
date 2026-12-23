#!/usr/bin/env node
// Lists main pages whose own code and local imports never render an EmptyState.
// Usage: node scripts/empty-state-audit.mjs [--strict]
import { readFileSync, readdirSync, existsSync, statSync } from "node:fs";
import { dirname, join, resolve } from "node:path";

const root = resolve(new URL("..", import.meta.url).pathname, "web/src");
// Pages that are never lists (auth, redirects, detail views) or are checked elsewhere.
const skip = new Set([
  "__root",
  "index",
  "login",
  "forgot-password",
  "reset-password",
  "accept-invite",
  "accept-team-invite",
  "action-confirm",
  "agent-sign-in",
  "oauth/consent",
  "welcome",
  "help",
]);
const dynamicSeg = /[$]/;
// A list route renders collections from a query hook.
const listSignal = /\.map\(/;

function walkRoutes(dir, out = []) {
  for (const name of readdirSync(dir)) {
    const full = join(dir, name);
    if (statSync(full).isDirectory()) walkRoutes(full, out);
    else if (
      /\.tsx$/.test(name) &&
      !/\.test\.tsx$/.test(name) &&
      !dynamicSeg.test(name)
    )
      out.push(full);
  }
  return out;
}

const marker = /EmptyState|empty-state|emptyTitle|[Ee]mpty[A-Z]\w*Title/;

function resolveImport(spec, from) {
  let base;
  if (spec.startsWith("@/")) base = join(root, spec.slice(2));
  else if (spec.startsWith(".")) base = join(dirname(from), spec);
  else return null;
  for (const ext of [".tsx", ".ts", "/index.tsx"]) {
    if (existsSync(base + ext) && statSync(base + ext).isFile())
      return base + ext;
  }
  return null;
}

function collect(file, depth) {
  const src = readFileSync(file, "utf8");
  if (depth === 0) return src;
  let all = src;
  for (const m of importSpecs(src)) {
    const target = resolveImport(m, file);
    if (target && !target.includes("/queries/"))
      all += collect(target, depth - 1);
  }
  return all;
}

function importSpecs(src) {
  return [
    ...src.matchAll(/from\s+'((?:@\/|\.)[^']*)'/g),
    ...src.matchAll(/import\(\s*'((?:@\/|\.)[^']*)'/g),
  ].map((m) => m[1]);
}

function hasEmptyState(file, depth) {
  const src = readFileSync(file, "utf8");
  if (marker.test(src)) return true;
  if (depth === 0) return false;
  for (const spec of importSpecs(src)) {
    const target = resolveImport(spec, file);
    if (
      target &&
      !target.includes("/queries/") &&
      hasEmptyState(target, depth - 1)
    )
      return true;
  }
  return false;
}

const missing = [];
let checked = 0;
const routesDir = join(root, "routes");
for (const file of walkRoutes(routesDir).sort()) {
  const page = file.slice(routesDir.length + 1).replace(/(\/index)?\.tsx$/, "");
  if (skip.has(page)) continue;
  // Thin route files only wire a component, so a list signal may live in an import.
  if (!listSignal.test(collect(file, 4))) continue;
  checked++;
  const ok = hasEmptyState(file, 4);
  console.log(`${ok ? "ok     " : "MISSING"} ${page}`);
  if (!ok) missing.push(page);
}
console.log(`\n${missing.length} of ${checked} pages have no empty state`);
if (missing.length && process.argv.includes("--strict")) process.exit(1);

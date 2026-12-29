#!/usr/bin/env node
// Fails when a public surface shows a headline number that differs from docs/public/facts.json.
import { readFileSync, readdirSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const root = join(dirname(fileURLToPath(import.meta.url)), "..");
const read = (f) => readFileSync(join(root, f), "utf8");
const facts = Object.fromEntries(JSON.parse(read("docs/public/facts.json")).facts.map((f) => [f.id, f]));
const apps = facts.templates_active.display;
const tools = facts.mcp_tools.display;
const engines = facts.database_engines.display;
const ram = facts.idle_rss.display;

// [pattern whose first group is the shown value, expected value]
const claims = [
  [/(\d+\+?) (?:active )?(?:one-click apps|catalog entries|templates in the catalog)/g, apps],
  [/(\d+) (?:\[)?(?:MCP tools|tools \| \[MCP\])/g, tools],
  [/(\d+) (?:database )?engines/g, engines],
  [/(?:idl(?:es|ing) at |binary, )(\d+ Mi?B)/g, ram],
  [/(\d+ Mi?B) (?:of )?RAM(?: at idle|, v)/g, ram],
];

const errors = [];
for (const file of ["README.md", "llms.txt", "docs/public/llms.txt"]) {
  read(file).split("\n").forEach((line, i) => {
    for (const [re, want] of claims) {
      for (const m of line.matchAll(re)) {
        if (m[1] !== want) errors.push(`${file}:${i + 1}: shows "${m[1]}", facts.json says "${want}"`);
      }
    }
  });
}

// Translations are matched on values only, the words around them differ per language.
const [ramNum] = ram.split(" ");
const translated = [apps, tools, engines].map((v) => [v, new RegExp(v.replace("+", "\\+"))]);
translated.push([ram, new RegExp(`${ramNum}\\s*(?:MiB|Mio|МиБ)`)]);
for (const name of readdirSync(join(root, "docs/i18n")).filter((n) => /^README\..+\.md$/.test(n))) {
  const text = read(`docs/i18n/${name}`);
  for (const [want, re] of translated) {
    if (!re.test(text)) errors.push(`docs/i18n/${name}: does not show "${want}"`);
  }
}

const cards = [apps, engines, tools, ram, "$0"];
for (const name of readdirSync(join(root, "docs/assets")).filter((n) => /^readme-stats-.*\.svg$/.test(n))) {
  const shown = [...read(`docs/assets/${name}`).matchAll(/font-size="42"[^>]*>([^<]*)</g)].map((m) => m[1]);
  if (shown.join("|") !== cards.join("|")) errors.push(`docs/assets/${name}: shows ${shown.join(", ")}`);
}

if (errors.length) {
  process.stderr.write(`${errors.join("\n")}\n`);
  process.exit(1);
}
process.stdout.write("public facts: ok\n");

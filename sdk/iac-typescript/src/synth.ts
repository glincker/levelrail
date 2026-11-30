import { existsSync, lstatSync, mkdirSync, writeFileSync } from "node:fs";
import { join, resolve, sep } from "node:path";
import type { Resource } from "./builders.ts";
import { limit } from "./guard.ts";
import { emitDocument } from "./yaml.ts";

export interface SynthResult {
  files: string[];
  warnings: string[];
}

// Cross references may point at live resources, so a miss is a warning only.
function crossRefs(resources: readonly Resource[]): string[] {
  const declared = new Set(resources.map((r) => `${r.kind}/${r.name}`));
  const warnings: string[] = [];
  for (const r of resources) {
    const spec = r.toDocument().spec as { project?: string; service?: { env?: { [k: string]: { from?: { database?: string } } } } } | undefined;
    if (spec?.project && !declared.has(`Project/${spec.project}`)) warnings.push(`${r.kind} ${r.name}: project ${spec.project} is not declared here`);
    for (const v of Object.values(spec?.service?.env ?? {})) {
      const dbName = v.from?.database;
      if (dbName && !declared.has(`Database/${dbName}`)) warnings.push(`${r.kind} ${r.name}: database ${dbName} is not declared here`);
    }
  }
  return warnings;
}

export function render(resources: readonly Resource[]): { name: string; text: string }[] {
  const seen = new Set<string>();
  const files: { name: string; text: string }[] = [];
  for (const r of resources) {
    const key = `${r.kind}/${r.name}`;
    if (seen.has(key)) throw new Error(`iac: duplicate resource ${key}`);
    seen.add(key);
    files.push({ name: `${r.kind.toLowerCase()}/${r.name}.yaml`, text: emitDocument(r.toDocument()) });
  }
  files.sort((a, b) => (a.name < b.name ? -1 : a.name > b.name ? 1 : 0));
  return files;
}

function refuseSymlinks(root: string, target: string): void {
  const parts = target.slice(root.length).split(sep).filter(Boolean);
  let cur = root;
  for (const p of ["", ...parts]) {
    cur = p === "" ? cur : join(cur, p);
    if (existsSync(cur) && lstatSync(cur).isSymbolicLink()) throw new Error(`iac: refusing to write through a symlink at ${cur}`);
  }
}

// dir "-" prints one multi-document stream instead of writing files.
export function synth(dir: string, resources: readonly Resource[]): SynthResult {
  const files = render(resources);
  const maxFiles = limit("LEVELRAIL_IAC_SYNTH_MAX_FILES", 500);
  const maxBytes = limit("LEVELRAIL_IAC_SYNTH_MAX_BYTES", 5 * 1024 * 1024);
  if (files.length > maxFiles) throw new Error(`iac: ${files.length} documents exceed LEVELRAIL_IAC_SYNTH_MAX_FILES (${maxFiles})`);
  const total = files.reduce((n, f) => n + f.text.length, 0);
  if (total > maxBytes) throw new Error(`iac: output of ${total} bytes exceeds LEVELRAIL_IAC_SYNTH_MAX_BYTES (${maxBytes})`);
  const warnings = crossRefs(resources);
  if (dir === "-") {
    process.stdout.write(files.map((f) => f.text).join("---\n"));
    return { files: files.map((f) => f.name), warnings };
  }
  const root = resolve(dir);
  refuseSymlinks(root, root);
  for (const f of files) {
    const target = resolve(root, f.name);
    if (!target.startsWith(root + sep)) throw new Error(`iac: ${f.name} escapes the output directory`);
    mkdirSync(resolve(target, ".."), { recursive: true });
    refuseSymlinks(root, target);
    writeFileSync(target, f.text);
  }
  return { files: files.map((f) => f.name), warnings };
}

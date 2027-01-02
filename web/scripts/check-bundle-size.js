#!/usr/bin/env node
import { readdirSync, readFileSync, statSync } from 'node:fs'
import path from 'node:path'
import { firstLoadRequests } from './first-load-requests.mjs'

const distDir = path.resolve(import.meta.dirname, '..', 'dist')
const distAssets = path.join(distDir, 'assets')

// Locks in the current main chunk size as a ceiling with headroom, not a
// target (2026-10-04): observability settings, health check
// presets/auto-detect, and Ask AI landed alongside session-link login,
// the Traffic page, and ingress-aware placement; each is route-split
// into its own chunk, so the growth here is the shared route table and
// new icon/i18n registrations, not unsplit feature code. Fulfills the
// per-chunk assertion vite.config.ts's visualizer comment calls
// deferred. Raised to 720 kB (2026-10-06) for roles, global environments, the
// environment switcher in the app shell and AI control: the new pages are
// route-split, the growth is the shell, route table and registrations.
const DEFAULT_BUDGET_BYTES = 720_000
const budgetBytes =
  Number(process.env.BUNDLE_SIZE_BUDGET_BYTES) || DEFAULT_BUDGET_BYTES

// BUDGET_MODE=warn|fail: warn annotates and exits 0; defaults to warn when CI is set, else fail.
const warnOnly =
  (process.env.BUDGET_MODE || (process.env.CI ? 'warn' : 'fail')) === 'warn'
function overBudget(message) {
  console.error(warnOnly ? `::warning::${message}` : message)
}

function toKb(bytes) {
  return (bytes / 1000).toFixed(1)
}

// mermaid ships every diagram type (architecture, mindmap, gitGraph, ...)
// as its own lazily-fetched chunk, several of them legitimately large
// (elk.js's layout engine, cytoscape, the shared chevrotain/langium-based
// parser core): none of that is ever downloaded unless a doc page actually
// uses that diagram type, so the general budget above doesn't apply to it.
// Identified by source module path via the build manifest (vite.config.ts
// only writes one when BUNDLE_MANIFEST=true, which CI's web-check job
// sets) rather than by output filename, since content-hash suffixes and
// Rollup's anonymous "chunk-XXXXXXXX" names for shared chunks change every
// build and aren't otherwise distinguishable from genuine app chunks.
// Leading path allowed: a symlinked node_modules (agent worktrees) keys modules as ../../x/node_modules/.
const EXEMPT_MODULE_RE =
  /(?:^|\/)node_modules\/(mermaid|@mermaid-js\/parser|elkjs|cytoscape[^/]*|chevrotain[^/]*|@chevrotain\/|langium|dagre-d3-es|khroma|cose-bilkent|@upsetjs\/venn\.js)\//

function loadExemptFiles() {
  let manifest
  try {
    manifest = JSON.parse(
      readFileSync(path.join(distDir, '.vite', 'manifest.json'), 'utf8'),
    )
  } catch {
    // No manifest (default local build): elkjs is the one mermaid chunk named
    // by module, so exempt it by filename rather than fail every local run.
    return new Set(
      readdirSync(distAssets).filter((name) => /^elk-[\w-]+\.js$/.test(name)),
    )
  }

  const keys = Object.keys(manifest)
  const exemptKeys = new Set(keys.filter((key) => EXEMPT_MODULE_RE.test(key)))

  // Some of mermaid's own shared/common chunks (e.g. its chevrotain-based
  // parser core) have no module path of their own in the manifest, only
  // an anonymous "_chunk-XXXX.js" key; a chunk like that is still exempt
  // when every entry that imports it is already exempt, i.e. it's pure
  // shared infrastructure reachable only from mermaid's own tree.
  let changed = true
  while (changed) {
    changed = false
    for (const key of keys) {
      if (exemptKeys.has(key)) continue
      const importers = keys.filter((k) => {
        const entry = manifest[k]
        return (
          (entry.imports || []).includes(key) ||
          (entry.dynamicImports || []).includes(key)
        )
      })
      if (importers.length > 0 && importers.every((k) => exemptKeys.has(k))) {
        exemptKeys.add(key)
        changed = true
      }
    }
  }

  const files = new Set()
  for (const key of exemptKeys) {
    const file = manifest[key]?.file
    if (file) files.add(path.basename(file))
  }
  return files
}

let entries
try {
  entries = readdirSync(distAssets)
} catch {
  console.error(
    `[check-bundle-size] no build output at ${distAssets}, run \`npm run build\` first`,
  )
  process.exit(1)
}

// Everything index.html pulls before first paint, which the per-chunk budget cannot see.
// Raised to 1779 kB (2026-11-05) for the 0.9.2 candidate: 1743.6 kB measured, 2% headroom.
// Raised to 1780 kB (2026-11-06 tags page): route table and nav registration, 1779.5 kB measured.
// Raised to 1806 kB (2026-12-13, 1.7.5): 2.9 kB of route and i18n registry rows for the hub, freezes, attempts, restore verify and cache purge; 1804.9 kB measured after the lazy sheet split.
// Raised to 2300 kB and chunk headroom to 50% (2026-12-27, owner): the gate is
// for accidental heavy imports, not a few kB of normal growth per release.
const FIRST_LOAD_BUDGET_BYTES =
  Number(process.env.FIRST_LOAD_BUDGET_BYTES) || 2_300_000

// Requests index.html makes before first paint: 12 measured on 2026-12-28
// (theme script, entry, 7 preloads, 2 stylesheets, font), 2 spare.
const FIRST_LOAD_REQUEST_BUDGET =
  Number(process.env.FIRST_LOAD_REQUEST_BUDGET) || 14

function firstLoadBytes() {
  const html = readFileSync(path.join(distDir, 'index.html'), 'utf8')
  const refs = [
    ...html.matchAll(/(?:src|href)="\/(assets\/[^"]+\.(?:js|css))"/g),
  ].map((m) => m[1])
  return refs.reduce(
    (sum, ref) => sum + statSync(path.join(distDir, ref)).size,
    0,
  )
}

const jsFiles = entries.filter((name) => name.endsWith('.js')).sort()
if (jsFiles.length === 0) {
  console.error(`[check-bundle-size] no .js chunks found in ${distAssets}`)
  process.exit(1)
}

// Locale groups come from vite-plugins/localeGroups.ts; a new or grown area has
// no entry in bundle-budgets.json, so name it instead of passing silently.
const LOCALE_REPORT_MIN_BYTES =
  Number(process.env.BUNDLE_LOCALE_REPORT_MIN_BYTES) || 30_000

function unbudgetedLocaleGroups() {
  const budgets = JSON.parse(
    readFileSync(path.join(distDir, '..', 'bundle-budgets.json'), 'utf8'),
  ).chunks
  return jsFiles.flatMap((file) => {
    const name = /^(locale-.+)-[\w-]{8}\.js$/.exec(file)?.[1]
    const size = statSync(path.join(distAssets, file)).size
    return name && !(name in budgets) && size >= LOCALE_REPORT_MIN_BYTES
      ? [`${name} (${toKb(size)} kB)`]
      : []
  })
}

const exemptFiles = loadExemptFiles()
const unbudgeted = unbudgetedLocaleGroups()
if (unbudgeted.length > 0) {
  console.warn(
    `[check-bundle-size] note: locale groups without a budget: ${unbudgeted.join(', ')}`,
  )
}

let failed = false
let checked = 0
for (const name of jsFiles) {
  if (exemptFiles.has(name)) continue
  checked++
  const size = statSync(path.join(distAssets, name)).size
  if (size > budgetBytes) {
    failed = true
    overBudget(
      `[check-bundle-size] FAIL ${name}: ${toKb(size)} kB exceeds budget of ${toKb(budgetBytes)} kB`,
    )
  }
}

const firstLoad = firstLoadBytes()
if (firstLoad > FIRST_LOAD_BUDGET_BYTES) {
  failed = true
  overBudget(
    `[check-bundle-size] FAIL first load ${toKb(firstLoad)} kB exceeds budget of ${toKb(FIRST_LOAD_BUDGET_BYTES)} kB`,
  )
}

const requests = firstLoadRequests(
  readFileSync(path.join(distDir, 'index.html'), 'utf8'),
)
if (requests.length > FIRST_LOAD_REQUEST_BUDGET) {
  overBudget(
    `[check-bundle-size] FAIL first load makes ${requests.length} requests, budget ${FIRST_LOAD_REQUEST_BUDGET}: ${requests.join(' ')}`,
  )
  failed = true
}

if (failed) {
  console.error(
    '[check-bundle-size] one or more chunks exceed the size budget. Fix: split large routes with dynamic import() (see web/vite.config.ts), then run: cd web && npm run build && npm run check-bundle-size. Report: node scripts/bundle-report.js',
  )
  if (!warnOnly) process.exit(1)
}

const exemptNote =
  exemptFiles.size > 0
    ? ` (${exemptFiles.size} exempt lazy dependency chunks skipped)`
    : ''
if (!failed) {
  console.log(
    `[check-bundle-size] all ${checked} chunks within ${toKb(budgetBytes)} kB budget, first load ${toKb(firstLoad)} kB of ${toKb(FIRST_LOAD_BUDGET_BYTES)} kB, ${requests.length} of ${FIRST_LOAD_REQUEST_BUDGET} first load requests${exemptNote}`,
  )
}

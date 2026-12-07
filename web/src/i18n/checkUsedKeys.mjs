// Usage: node src/i18n/checkUsedKeys.mjs (from web/)
// Best effort static scan: lists literal t('ns:key') and t('key') keys used in src that are missing from locales/en.
// Dynamic keys (template strings, variables) are skipped. Exits 1 when any missing key is found.
import { existsSync, readdirSync, readFileSync, statSync } from 'node:fs'
import { dirname, join, relative } from 'node:path'
import { fileURLToPath } from 'node:url'

const SRC = join(dirname(fileURLToPath(import.meta.url)), '..')
const EN = join(SRC, 'locales', 'en')
const PLURALS = ['', '_zero', '_one', '_two', '_few', '_many', '_other']
const cache = new Map()

function flatten(node, prefix, out) {
  for (const [k, v] of Object.entries(node)) {
    const key = prefix ? `${prefix}.${k}` : k
    if (v && typeof v === 'object') flatten(v, key, out)
    else out.add(key)
  }
  return out
}

function keysOf(ns) {
  if (!cache.has(ns)) {
    const file = join(EN, `${ns}.json`)
    cache.set(
      ns,
      existsSync(file)
        ? flatten(JSON.parse(readFileSync(file, 'utf8')), '', new Set())
        : null,
    )
  }
  return cache.get(ns)
}

function walk(dir, files) {
  for (const name of readdirSync(dir)) {
    if (name === 'locales' || name === 'node_modules') continue
    const p = join(dir, name)
    if (statSync(p).isDirectory()) walk(p, files)
    else if (/\.(ts|tsx)$/.test(name) && !/\.(test|gen)\./.test(name))
      files.push(p)
  }
  return files
}

const missing = []
for (const file of walk(SRC, [])) {
  const text = readFileSync(file, 'utf8')
  // Each `const { t: alias } = useTranslation('ns')` binds an alias to namespaces (a file may bind one alias twice).
  const aliases = new Map()
  for (const m of text.matchAll(
    /\{\s*t(?:\s*:\s*(\w+))?[^}]*\}\s*=\s*useTranslation\(\s*(?:'([\w-]+)')?([^)]*)\)/g,
  )) {
    // A keyPrefix rewrites every key, so those bindings cannot be checked statically.
    if (/keyPrefix/.test(m[3])) continue
    m[2] ??= 'common'
    aliases.set(m[1] ?? 't', [...(aliases.get(m[1] ?? 't') ?? []), m[2]])
  }
  for (const m of text.matchAll(/(?<![\w.])(\w+)\(\s*'([^'$\\]+)'/g)) {
    const bound = aliases.get(m[1])
    const raw = m[2]
    if (!/^[\w.-]+(:[\w.-]+)?$/.test(raw)) continue
    const colon = raw.indexOf(':')
    // Without a binding only an explicit ns:key is checkable, and only for the plain `t` name.
    if (!bound && (colon < 0 || m[1] !== 't')) continue
    const key = colon > 0 ? raw.slice(colon + 1) : raw
    const namespaces = colon > 0 ? [raw.slice(0, colon)] : bound
    const known = namespaces.map(keysOf).filter(Boolean)
    if (known.length === 0) {
      if (colon > 0) missing.push(`${relative(SRC, file)}: ${raw}`)
      continue
    }
    if (!known.some((keys) => PLURALS.some((s) => keys.has(key + s))))
      missing.push(`${relative(SRC, file)}: ${namespaces[0]}:${key}`)
  }
}

for (const line of missing) console.error(line)
console.log(`${missing.length} missing keys`)
process.exit(missing.length ? 1 : 0)

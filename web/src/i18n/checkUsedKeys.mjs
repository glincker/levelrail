// Usage: node src/i18n/checkUsedKeys.mjs (from web/)
// Best effort static scan: lists literal t('ns:key') and t('key') keys used in src that are missing from locales/en.
// Template keys are checked by their static prefix; fully dynamic keys are skipped. Exits 1 when any missing key is found.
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

// Text from `from` up to the paren that closes the call (naive: ignores parens inside strings).
function callArgs(text, from) {
  let depth = 1
  let i = from
  for (; i < text.length && depth > 0; i++) {
    if (text[i] === '(') depth++
    else if (text[i] === ')') depth--
  }
  return text.slice(from, i)
}

const missing = []
for (const file of walk(SRC, [])) {
  const text = readFileSync(file, 'utf8')
  // Each `const { t: alias } = useTranslation('ns')` binds an alias to namespaces (a file may bind one alias twice).
  const aliases = new Map()
  const skipped = new Set()
  for (const m of text.matchAll(
    /\{\s*t(?:\s*:\s*(\w+))?[^}]*\}\s*=\s*useTranslation\(\s*(\[[^\]]*\]|'[\w-]+')?([^)]*)\)/g,
  )) {
    const alias = m[1] ?? 't'
    // A keyPrefix rewrites every key, so an alias bound with one cannot be checked statically.
    if (/keyPrefix/.test(m[3])) {
      skipped.add(alias)
      continue
    }
    const nss = m[2]
      ? [...m[2].matchAll(/'([\w-]+)'/g)].map((x) => x[1])
      : ['common']
    aliases.set(alias, [...(aliases.get(alias) ?? []), ...nss])
  }
  // `const t = useUntypedNamespaceT('ns')` and a `t: TFunction<'ns'>` parameter also bind an alias.
  for (const m of text.matchAll(
    /(?:const\s+(\w+)\s*=\s*useUntypedNamespaceT|\b(\w+)\s*:\s*TFunction)\s*[(<]\s*'([\w-]+)'/g,
  )) {
    const alias = m[1] ?? m[2]
    aliases.set(alias, [...(aliases.get(alias) ?? []), m[3]])
  }
  for (const alias of skipped) aliases.delete(alias)
  // Literal keys must exist; a template key such as `status.${x}` needs at least one key under its static prefix.
  const calls = /(?<![\w.])(\w+)\(\s*(?:'([^'$\\]+)'|`([^`$\\]*)\$\{)/g
  for (const m of text.matchAll(calls)) {
    if (skipped.has(m[1])) continue
    const bound = aliases.get(m[1])
    const isPrefix = m[2] === undefined
    const raw = m[2] ?? m[3]
    if (!/^[\w.-]+(:[\w.-]*)?$/.test(raw)) continue
    const colon = raw.indexOf(':')
    // Without a binding only an explicit ns:key is checkable, and only for the plain `t` name.
    if (!bound && (colon < 0 || m[1] !== 't')) continue
    const key = colon > 0 ? raw.slice(colon + 1) : raw
    // An explicit `{ ns: 'x' }` option in the same call overrides the binding.
    const nsOpt = callArgs(text, m.index + m[0].length).match(
      /\bns:\s*'([\w-]+)'/,
    )
    const namespaces =
      colon > 0 ? [raw.slice(0, colon)] : nsOpt ? [nsOpt[1]] : bound
    const known = namespaces.map(keysOf).filter(Boolean)
    if (known.length === 0) {
      if (colon > 0) missing.push(`${relative(SRC, file)}: ${raw}`)
      continue
    }
    const found = isPrefix
      ? key === '' ||
        known.some((keys) => [...keys].some((k) => k.startsWith(key)))
      : known.some((keys) => PLURALS.some((s) => keys.has(key + s)))
    if (!found)
      missing.push(
        `${relative(SRC, file)}: ${namespaces[0]}:${key}${isPrefix ? '${...}' : ''}`,
      )
  }
}

for (const line of missing) console.error(line)
console.log(`${missing.length} missing keys`)
process.exit(missing.length ? 1 : 0)

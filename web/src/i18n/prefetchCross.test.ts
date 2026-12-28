import { readdirSync, readFileSync } from 'node:fs'
import { join } from 'node:path'
import { describe, expect, it } from 'vitest'
import { CROSS_NAMESPACES } from './prefetch'

const SRC = join(__dirname, '..')
const SKIP = ['locales', 'test', 'i18n', 'dev']
const known = new Set(
  readdirSync(join(SRC, 'locales', 'en')).map((f) => f.replace(/\.json$/, '')),
)

function sources(dir: string): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap((e) => {
    const path = join(dir, e.name)
    if (e.isDirectory()) return SKIP.includes(e.name) ? [] : sources(path)
    return /\.tsx?$/.test(e.name) && !/\.test\./.test(e.name) ? [path] : []
  })
}

// Namespaces a file reads that its own useTranslation calls do not load.
function unloadedRefs(code: string): string[] {
  const own = new Set(['common'])
  for (const call of code.matchAll(
    /useTranslation\(\s*(\[[^\]]*\]|['"][^'"]+['"])/g,
  )) {
    for (const name of call[1]!.matchAll(/['"]([^'"]+)['"]/g)) own.add(name[1]!)
  }
  return [
    ...code.matchAll(/['"`]([a-zA-Z0-9]+):[a-zA-Z$]/g),
    ...code.matchAll(/\bns:\s*['"]([a-zA-Z0-9]+)['"]/g),
  ]
    .map((m) => m[1]!)
    .filter((ns) => known.has(ns) && !own.has(ns))
}

describe('cross-referenced namespaces', () => {
  it('are all prefetched', () => {
    const missing = sources(SRC)
      .flatMap((f) => unloadedRefs(readFileSync(f, 'utf8')))
      .filter((ns) => !CROSS_NAMESPACES.includes(ns))
    expect(
      [...new Set(missing)],
      'Load the namespace with useTranslation, or add it to CROSS_NAMESPACES in prefetch.ts',
    ).toEqual([])
  })
})

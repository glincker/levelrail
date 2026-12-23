import { readdirSync, readFileSync, statSync } from 'node:fs'
import { join, relative } from 'node:path'
import { describe, expect, it } from 'vitest'
import { TRUNCATION_ALLOWLIST } from './truncationAllowlist'

const SRC = join(__dirname, '..', '..')
const CLIP = /(?<![\w-])(truncate|line-clamp-\d+|text-ellipsis)(?![\w-])/g
const SKIP = /\.test\.|\.gen\.|\.d\.ts$|\/locales\//

function walk(dir: string, out: string[] = []): string[] {
  for (const name of readdirSync(dir)) {
    const p = join(dir, name)
    if (statSync(p).isDirectory()) walk(p, out)
    else if (/\.(tsx|ts)$/.test(name) && !SKIP.test(p)) out.push(p)
  }
  return out
}

describe('truncation guard', () => {
  const counts = new Map<string, number>()
  for (const f of walk(SRC)) {
    const n = readFileSync(f, 'utf8').match(CLIP)?.length ?? 0
    if (n > 0) counts.set(relative(SRC, f), n)
  }

  it('no file adds a clip class beyond its classified allowance', () => {
    const over = [...counts].filter(
      ([f, n]) => n > (TRUNCATION_ALLOWLIST[f]?.max ?? 0),
    )
    expect(over, 'wrap the value in TruncatedText or classify it').toEqual([])
  })

  it('allowlist entries are real and justified', () => {
    for (const [f, e] of Object.entries(TRUNCATION_ALLOWLIST)) {
      expect(counts.has(f), `${f} no longer clips, drop it`).toBe(true)
      expect(e.reason).not.toBe('')
    }
  })
})

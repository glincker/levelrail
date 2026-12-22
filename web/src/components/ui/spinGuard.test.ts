import { readdirSync, readFileSync, statSync } from 'node:fs'
import { join, relative } from 'node:path'
import { describe, expect, it } from 'vitest'
import { SPIN_ALLOWLIST } from './spinAllowlist'

const SRC = join(__dirname, '..', '..')

function walk(dir: string, out: string[] = []): string[] {
  for (const name of readdirSync(dir)) {
    const p = join(dir, name)
    if (statSync(p).isDirectory()) walk(p, out)
    else if (/\.tsx?$/.test(name) && !/\.test\./.test(name)) out.push(p)
  }
  return out
}

describe('spin guard', () => {
  it('has no animate-spin outside the allowlist, and the allowlist has no stale rows', () => {
    const using = walk(SRC)
      .map((p) => relative(SRC, p))
      .filter((rel) => rel !== 'components/ui/spinAllowlist.ts')
      .filter((rel) =>
        readFileSync(join(SRC, rel), 'utf8').includes('animate-spin'),
      )
    const allowed = new Set(Object.keys(SPIN_ALLOWLIST))
    expect(using.filter((f) => !allowed.has(f))).toEqual([])
    expect(
      Object.keys(SPIN_ALLOWLIST).filter((f) => !using.includes(f)),
    ).toEqual([])
  })
})

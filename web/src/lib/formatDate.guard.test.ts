import { readdirSync, readFileSync } from 'node:fs'
import { join } from 'node:path'
import { describe, expect, it } from 'vitest'

// Ratchet: bare toLocale* calls ignore the active language and time zone. May only shrink.
const RATCHET = 90

function walk(dir: string, out: string[] = []): string[] {
  for (const e of readdirSync(dir, { withFileTypes: true })) {
    const p = join(dir, e.name)
    if (e.isDirectory()) walk(p, out)
    else if (/\.tsx?$/.test(e.name) && !/\.test\.|formatDate\.ts$/.test(e.name))
      out.push(p)
  }
  return out
}

describe('formatDate guard', () => {
  it('does not add bare toLocale* calls', () => {
    const re = /\.toLocale(String|DateString|TimeString)\(/g
    let count = 0
    for (const f of walk(join(__dirname, '..'))) {
      count += (readFileSync(f, 'utf8').match(re) ?? []).length
    }
    expect(count).toBeLessThanOrEqual(RATCHET)
  })
})

import { readdirSync, readFileSync } from 'node:fs'
import { join } from 'node:path'
import { describe, expect, it } from 'vitest'

// A raw table must scroll inside its card, or be screen reader only. Table from ui/table wraps itself.
export function unwrappedTables(source: string): number {
  let bad = 0
  for (const m of source.matchAll(/<table(?=[\s>])/g)) {
    const before = source.slice(Math.max(0, m.index - 300), m.index)
    const tag = source.slice(m.index).split('>')[0] ?? ''
    if (!/overflow-(x-)?(auto|scroll)/.test(before) && !/sr-only/.test(tag)) {
      bad++
    }
  }
  return bad
}

function walk(dir: string, out: string[] = []): string[] {
  for (const e of readdirSync(dir, { withFileTypes: true })) {
    const p = join(dir, e.name)
    if (e.isDirectory()) walk(p, out)
    else if (p.endsWith('.tsx') && !p.endsWith('.test.tsx')) out.push(p)
  }
  return out
}

describe('table overflow guard', () => {
  it('flags a table with no scroll wrapper', () => {
    expect(
      unwrappedTables('<div><table className="w-full"></table></div>'),
    ).toBe(1)
    expect(
      unwrappedTables('<div className="overflow-x-auto"><table></table></div>'),
    ).toBe(0)
  })

  it('finds no unwrapped table in the app', () => {
    const src = join(__dirname, '..', '..')
    const offenders = walk(src).filter(
      (p) =>
        !p.endsWith(join('ui', 'table.tsx')) &&
        unwrappedTables(readFileSync(p, 'utf8')) > 0,
    )
    expect(offenders).toEqual([])
  })
})

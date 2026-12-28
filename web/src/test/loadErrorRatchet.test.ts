import { readdirSync, readFileSync, statSync } from 'node:fs'
import { join, relative } from 'node:path'
import { describe, expect, it } from 'vitest'

const SRC = join(__dirname, '..')

// Ratchet: files that can show "nothing here" after a failed load. May only shrink.
const UNHANDLED_RATCHET = 76

const EMPTY = /<EmptyState\b|\.length === 0/
const FETCHES =
  /\b(?:useQuery|useInfiniteQuery)\(|\buse(?!Suspense)[A-Z]\w*(?:Optional|Query)\(/
const HANDLES = /isError|isLoadingError|<LoadError|<ApiErrorAlert|\.error\b/

function walk(dir: string, out: string[] = []): string[] {
  for (const name of readdirSync(dir)) {
    const p = join(dir, name)
    if (statSync(p).isDirectory()) walk(p, out)
    else if (p.endsWith('.tsx') && !/\.(test|spec)\.tsx$/.test(p)) out.push(p)
  }
  return out
}

function unhandled(src: string): boolean {
  return EMPTY.test(src) && FETCHES.test(src) && !HANDLES.test(src)
}

const offenders = ['components', 'routes']
  .flatMap((d) => walk(join(SRC, d)))
  .filter((f) => unhandled(readFileSync(f, 'utf8')))
  .map((f) => relative(SRC, f))

describe('load error ratchet', () => {
  it('flags an empty state with no error handling', () => {
    const bad = 'const q = useQuery(o); return q.data ?? <EmptyState />'
    expect(unhandled(bad)).toBe(true)
    expect(unhandled(`${bad}; q.isError`)).toBe(false)
  })

  it('does not add a file that hides a failed load', () => {
    expect(offenders.length, offenders.join('\n')).toBeLessThanOrEqual(
      UNHANDLED_RATCHET,
    )
  })
})

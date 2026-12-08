import { readdirSync, readFileSync, statSync } from 'node:fs'
import { join } from 'node:path'
import { describe, expect, it } from 'vitest'

const SRC = join(__dirname, '..')
const ROOTS = ['components', 'routes'].map((d) => join(SRC, d))

// Ratchet: hardcoded English aria-label/title literals. May only shrink.
const LITERAL_RATCHET = 173

function walk(dir: string, out: string[] = []): string[] {
  for (const name of readdirSync(dir)) {
    const p = join(dir, name)
    if (statSync(p).isDirectory()) walk(p, out)
    else if (p.endsWith('.tsx') && !/\.(test|spec)\.tsx$/.test(p)) out.push(p)
  }
  return out
}

const files = ROOTS.flatMap((r) => walk(r))

function iconNames(src: string): string[] {
  const names = ['UiGlyph']
  const re = /import\s*\{([^}]*)\}\s*from\s*'@thesvg\/ui-react'/g
  for (const m of src.matchAll(re)) {
    for (const part of (m[1] ?? '').split(',')) {
      const n = part
        .trim()
        .split(/\s+as\s+/)
        .pop()
      if (n) names.push(n)
    }
  }
  return names
}

function iconOnlyWithoutName(src: string): string[] {
  const icons = iconNames(src).join('|')
  const re = new RegExp(
    `<(button|Button|a)\\b((?:[^<>]|=>)*?)>\\s*<(?:${icons})\\b(?:[^<>]|=>)*?/>\\s*</\\1>`,
    'g',
  )
  const bad: string[] = []
  for (const m of src.matchAll(re)) {
    if (!/aria-label|aria-labelledby|title=/.test(m[2] ?? ''))
      bad.push(m[0].slice(0, 80))
  }
  return bad
}

const LITERAL = /\b(?:aria-label|title)="[A-Za-z][^"]*"/g

describe('accessible names guard', () => {
  it('icon-only buttons and links carry an accessible name', () => {
    const offenders = files.flatMap((f) =>
      iconOnlyWithoutName(readFileSync(f, 'utf8')).map(
        (s) => `${f.slice(SRC.length)}: ${s}`,
      ),
    )
    expect(offenders).toEqual([])
  })

  it('hardcoded English aria-label and title literals only shrink', () => {
    const count = files.reduce(
      (n, f) => n + (readFileSync(f, 'utf8').match(LITERAL)?.length ?? 0),
      0,
    )
    expect(count).toBeLessThanOrEqual(LITERAL_RATCHET)
  })
})

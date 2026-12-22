import { readdirSync, readFileSync, statSync } from 'node:fs'
import { join, relative } from 'node:path'
import { describe, expect, it } from 'vitest'

// Raw base-ui overlays skip the shared glass surface; only these files may import them.
const ALLOWED = new Set([
  'components/CommandPalette.tsx',
  'components/StageOverlay.tsx',
])
const RAW = /@base-ui\/react\/(dialog|alert-dialog)/
const SRC = join(__dirname, '..', '..')

function walk(dir: string, out: string[] = []): string[] {
  for (const name of readdirSync(dir)) {
    const p = join(dir, name)
    if (statSync(p).isDirectory()) walk(p, out)
    else if (/\.tsx?$/.test(name) && !/\.test\./.test(name)) out.push(p)
  }
  return out
}

describe('overlay primitive guard', () => {
  it('imports the raw base-ui dialog only inside components/ui or the allowlist', () => {
    const offenders = walk(SRC)
      .map((p) => relative(SRC, p))
      .filter((rel) => !rel.startsWith('components/ui/') && !ALLOWED.has(rel))
      .filter((rel) => RAW.test(readFileSync(join(SRC, rel), 'utf8')))
    expect(offenders).toEqual([])
  })
})

import { describe, expect, it } from 'vitest'
import { changeMarkers, deployIdOf } from './changeMarkers'
import type { AppChange } from '@/queries/appChanges'

const mk = (over: Partial<AppChange>): AppChange => ({
  at: '2026-12-18T10:00:00Z',
  kind: 'config',
  actor: 'a',
  title: 't',
  ...over,
})

describe('changeMarkers', () => {
  const from = Date.parse('2026-12-18T09:00:00Z')
  const to = Date.parse('2026-12-18T11:00:00Z')
  it('maps deploys to clickable markers and filters the window', () => {
    const out = changeMarkers(
      [
        mk({ at: '2026-12-18T10:30:00Z', kind: 'deploy', ref: 'deploy:d1' }),
        mk({ at: '2026-12-18T10:00:00Z' }),
        mk({ at: '2026-12-18T08:00:00Z' }),
      ],
      from,
      to,
      (c, isDeploy) => `${isDeploy ? 'D' : 'C'}:${c.title}`,
    )
    expect(out.map((m) => m.kind)).toEqual([undefined, 'deploy'])
    expect(out[1]?.key).toBe('d1')
    expect(out[1]?.tooltip).toBe('D:t')
  })
  it('extracts deploy ids only from deploy refs', () => {
    expect(deployIdOf(mk({ ref: 'event:x' }))).toBeNull()
    expect(deployIdOf(mk({ ref: 'deploy:abc' }))).toBe('abc')
  })
})

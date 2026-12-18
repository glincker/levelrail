import { describe, expect, it, vi } from 'vitest'
import {
  dominantProjectId,
  groupOncePerRun,
  importGroupName,
  summarizeImport,
} from './appImportSummary'
import type { AppImportItem } from '../queries/appImport'

function item(over: Partial<AppImportItem>, project = 'shop'): AppImportItem {
  return {
    source_id: over.name ?? 'x',
    name: 'x',
    kind: 'app',
    state: 'staged',
    selected: true,
    entry: {
      source_id: 'x',
      name: 'x',
      kind: 'app',
      project,
      source: 'compose',
      env: { plain: 2, secret: 1, empty: 0 },
      volumes: [
        { name: 'd', container_path: '/d', size_bytes: 1, size_known: true },
      ],
    },
    ...over,
  } as AppImportItem
}

describe('appImportSummary', () => {
  it('counts created, failed, volumes and env vars', () => {
    const s = summarizeImport([
      item({ name: 'a', target: 'a' }),
      item({ name: 'b', target: 'b' }),
      item({ name: 'c', state: 'stage-failed', reason: 'boom' }),
      item({ name: 'd', selected: false, target: 'd' }),
    ])
    expect(s.created).toHaveLength(2)
    expect(s.failed).toHaveLength(1)
    expect(s.volumes).toBe(2)
    expect(s.envVars).toBe(6)
    expect(importGroupName(s.created)).toBe('shop')
  })

  it('picks the project holding most apps', () => {
    const m = new Map([
      ['a', 'p1'],
      ['b', 'p2'],
      ['c', 'p2'],
    ])
    expect(dominantProjectId(['a', 'b', 'c'], m)).toBe('p2')
    expect(dominantProjectId(['z'], m)).toBe('')
  })

  it('creates the group once per run id', async () => {
    const create = vi.fn().mockResolvedValue('g1')
    const a = await groupOncePerRun('run-1', create)
    const b = await groupOncePerRun('run-1', create)
    expect([a, b]).toEqual(['g1', 'g1'])
    expect(create).toHaveBeenCalledTimes(1)
  })
})

import { describe, expect, it } from 'vitest'
import { canvasQuickActions } from './canvasQuickActions'

describe('canvasQuickActions', () => {
  it('gives an app node logs and scale as links', () => {
    expect(canvasQuickActions({ kind: 'app' }, { can: () => true })).toEqual([
      { key: 'logs', kind: 'link' },
      { key: 'scale', kind: 'link' },
    ])
  })
  it('gives a database only logs', () => {
    expect(canvasQuickActions({ kind: 'database' })).toEqual([
      { key: 'logs', kind: 'link' },
    ])
  })
  it('never offers a mutating draft action, even to an operator', () => {
    const all = canvasQuickActions({ kind: 'app' }, { can: () => true })
    expect(all.some((a) => a.kind === 'draft')).toBe(false)
  })
  it('gives a viewer the same links and other kinds nothing', () => {
    expect(
      canvasQuickActions({ kind: 'app' }, { can: () => false }),
    ).toHaveLength(2)
    expect(canvasQuickActions({ kind: 'volume' })).toEqual([])
  })
  it('returns empty for missing or draft nodes', () => {
    expect(canvasQuickActions(null)).toEqual([])
    expect(canvasQuickActions(undefined)).toEqual([])
    expect(canvasQuickActions({ kind: 'app', draft: true })).toEqual([])
  })
})

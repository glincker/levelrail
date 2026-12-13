import { describe, expect, it } from 'vitest'
import type { CleanupTarget } from '../types/cleanup'
import {
  assessCleanupDisk,
  modeBadgeOf,
  reclaimableBytes,
  validPercents,
} from './cleanupDisk'

describe('assessCleanupDisk', () => {
  it('classifies free space against the trigger', () => {
    expect(assessCleanupDisk(100, 50, 10, 5)?.state).toBe('healthy')
    expect(assessCleanupDisk(100, 12, 10, 5)?.state).toBe('soon')
    const over = assessCleanupDisk(100, 4, 10, 5)
    expect(over?.state).toBe('over')
    expect(over?.thresholdUsedPercent).toBe(90)
    expect(over?.usedPercent).toBe(96)
  })
  it('returns nothing without a total', () => {
    expect(assessCleanupDisk(undefined, 1)).toBeUndefined()
    expect(assessCleanupDisk(0, 0)).toBeUndefined()
  })
})

describe('validPercents', () => {
  it('needs the target above the trigger', () => {
    expect(validPercents(10, 20)).toBe(true)
    expect(validPercents(20, 20)).toBe(false)
    expect(validPercents(0, 20)).toBe(false)
    expect(validPercents(10, 96)).toBe(false)
    expect(validPercents(10.5, 20)).toBe(false)
  })
})

function t(over: Partial<CleanupTarget>): CleanupTarget {
  return {
    id: 'x',
    category: 'docker',
    title: 'x',
    description: '',
    policy_key: 'k',
    days: 7,
    mode: 'on',
    origin: 'existing',
    destructive: true,
    floor: 0,
    usage: { rows: 1, bytes: 1 },
    last_run: null,
    next_run: null,
    ...over,
  }
}

describe('modeBadgeOf and reclaimableBytes', () => {
  it('lets preview win and maps off to manual', () => {
    expect(modeBadgeOf([t({}), t({ mode: 'preview' })])).toBe('preview')
    expect(modeBadgeOf([t({}), t({})])).toBe('auto')
    expect(modeBadgeOf([t({ mode: 'off' })])).toBe('manual')
  })
  it('sums only reported figures', () => {
    expect(reclaimableBytes([t({})])).toBeNull()
    expect(
      reclaimableBytes([
        t({ reclaimable_bytes: 5 }),
        t({ reclaimable_bytes: 7 }),
      ]),
    ).toBe(12)
  })
})

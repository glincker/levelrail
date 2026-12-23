import { describe, expect, it } from 'vitest'
import {
  isBackupStale,
  preflightVerdict,
  UPDATE_CARD_BACKUP_FUTURE_TOLERANCE_MS,
} from './updateCardVerdict'
import type { UpdatePreflight } from '../queries/updates'

const base = { blocked: false, verdict: 'go', blockers: [], checks: [] }

describe('preflightVerdict', () => {
  it('reads a null or missing checks list as empty', () => {
    const nullChecks = { ...base, checks: null } as unknown as UpdatePreflight
    expect(preflightVerdict(nullChecks)).toEqual({ kind: 'ready' })
    const blocked = {
      ...base,
      blocked: true,
      checks: null,
    } as unknown as UpdatePreflight
    expect(preflightVerdict(blocked)).toEqual({ kind: 'blocked', reason: '' })
  })

  it('counts warn checks', () => {
    const p = {
      ...base,
      checks: [{ status: 'warn' }, { status: 'warn' }, { status: 'ok' }],
    } as unknown as UpdatePreflight
    expect(preflightVerdict(p)).toEqual({ kind: 'warnings', count: 2 })
  })
})

describe('isBackupStale', () => {
  const now = Date.parse('2026-12-20T12:00:00Z')
  it('is stale when missing or unparsable', () => {
    expect(isBackupStale(undefined, now, 24)).toBe(true)
    expect(isBackupStale('not a date', now, 24)).toBe(true)
  })
  it('is fresh inside the window and stale outside', () => {
    expect(isBackupStale('2026-12-20T08:00:00Z', now, 24)).toBe(false)
    expect(isBackupStale('2026-12-18T08:00:00Z', now, 24)).toBe(true)
  })
  it('treats a slightly future stamp as fresh and a far future one as stale', () => {
    const near = new Date(
      now + UPDATE_CARD_BACKUP_FUTURE_TOLERANCE_MS - 1000,
    ).toISOString()
    const far = new Date(
      now + UPDATE_CARD_BACKUP_FUTURE_TOLERANCE_MS + 1000,
    ).toISOString()
    expect(isBackupStale(near, now, 24)).toBe(false)
    expect(isBackupStale(far, now, 24)).toBe(true)
  })
})

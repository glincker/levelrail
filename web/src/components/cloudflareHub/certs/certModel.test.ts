import { describe, expect, it } from 'vitest'
import { certWarnDays, expiryState } from './certModel'

const NOW = Date.parse('2026-12-14T00:00:00Z')
const IN_40_DAYS = '2027-01-23T00:00:00Z'

describe('certWarnDays', () => {
  it('uses the runtime value within range', () => {
    expect(certWarnDays(60)).toBe(60)
  })
  it('falls back to 30 when missing or out of range', () => {
    expect(certWarnDays(undefined)).toBe(30)
    expect(certWarnDays(0)).toBe(30)
    expect(certWarnDays(400)).toBe(30)
  })
})

describe('expiryState', () => {
  it('warns inside the configured window only', () => {
    expect(expiryState(IN_40_DAYS, 30, NOW)).toBe('ok')
    expect(expiryState(IN_40_DAYS, 60, NOW)).toBe('warn')
  })
})

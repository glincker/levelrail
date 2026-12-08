import { afterEach, describe, expect, it } from 'vitest'
import { setActiveLocale } from './activeLocale'
import { formatDateTime, formatNumber } from './formatDate'
import { setUserTimezone } from './userPreferences'

const iso = '2026-03-04T23:30:00Z'

describe('formatDate', () => {
  afterEach(() => {
    setActiveLocale('en')
    setUserTimezone('')
  })

  it('differs by active locale', () => {
    setUserTimezone('UTC')
    setActiveLocale('en')
    const en = formatDateTime(iso)
    setActiveLocale('ja')
    const ja = formatDateTime(iso)
    setActiveLocale('de')
    const de = formatDateTime(iso)
    expect(new Set([en, ja, de]).size).toBe(3)
    expect(formatNumber(1234567.5)).toContain('.')
    expect(formatNumber(1234567.5)).toContain(',')
  })

  it('respects the user time zone', () => {
    setActiveLocale('en')
    setUserTimezone('UTC')
    expect(formatDateTime(iso)).toContain('11:30:00')
    setUserTimezone('Asia/Tokyo')
    expect(formatDateTime(iso)).toContain('8:30:00')
  })

  it('returns the fallback for invalid input', () => {
    expect(formatDateTime('nope', undefined, '-')).toBe('-')
  })
})

import { describe, expect, it, vi } from 'vitest'
import {
  ageInDays,
  formatAge,
  formatCount,
  formatShortMs,
  formatShortSeconds,
} from './format'

describe('formatAge', () => {
  it('returns the fallback for an undefined timestamp', () => {
    expect(formatAge(undefined)).toBe('unknown')
    expect(formatAge(undefined, 'never set')).toBe('never set')
  })

  it('returns the fallback for an unparseable timestamp', () => {
    expect(formatAge('not-a-date')).toBe('unknown')
  })

  it('renders "just now" for a timestamp seconds ago', () => {
    const now = new Date('2026-09-20T12:00:00Z')
    vi.useFakeTimers()
    vi.setSystemTime(now)
    expect(formatAge('2026-09-20T11:59:50Z')).toBe('just now')
    vi.useRealTimers()
  })

  it('renders days ago for a multi-day-old timestamp', () => {
    const now = new Date('2026-09-20T12:00:00Z')
    vi.useFakeTimers()
    vi.setSystemTime(now)
    expect(formatAge('2026-09-16T12:00:00Z')).toBe('4 days ago')
    vi.useRealTimers()
  })

  it('renders months ago for a timestamp beyond 30 days', () => {
    const now = new Date('2026-09-20T12:00:00Z')
    vi.useFakeTimers()
    vi.setSystemTime(now)
    expect(formatAge('2026-06-20T12:00:00Z')).toBe('3 months ago')
    vi.useRealTimers()
  })
})

describe('ageInDays', () => {
  it('returns null for an undefined or unparseable timestamp', () => {
    expect(ageInDays(undefined)).toBeNull()
    expect(ageInDays('garbage')).toBeNull()
  })

  it('returns the whole number of elapsed days', () => {
    const now = new Date('2026-09-20T12:00:00Z')
    vi.useFakeTimers()
    vi.setSystemTime(now)
    expect(ageInDays('2026-06-22T12:00:00Z')).toBe(90)
    vi.useRealTimers()
  })
})

describe('formatShortMs', () => {
  it('switches to seconds, and to minutes only when asked', () => {
    expect(formatShortMs(849.6)).toBe('850 ms')
    expect(formatShortMs(1500)).toBe('1.5 s')
    expect(formatShortMs(125_000)).toBe('125.0 s')
    expect(formatShortMs(125_000, { minutes: true })).toBe('2 m 5 s')
  })
})

describe('formatShortSeconds', () => {
  it.each([
    ['compact', -5, '0s'],
    ['compact', 600, '10m'],
    ['compact', 7200, '2h'],
    ['pair', 45, '45s'],
    ['pair', 125, '2m 5s'],
    ['pair', 120, '2m'],
    ['floor', 90_000, '1d'],
    ['floor', 7199, '1h'],
    ['floor', 59, '0m'],
    ['spaced', 89, '89 s'],
    ['spaced', 600, '10 min'],
    ['spaced', 5400, '1.5 h'],
  ] as const)('%s %i', (style, seconds, want) => {
    expect(formatShortSeconds(seconds, style)).toBe(want)
  })
})

describe('formatCount', () => {
  it('groups digits for the given locale', () => {
    expect(formatCount(1234567, undefined, 'en')).toBe('1,234,567')
    expect(formatCount(1234567, undefined, 'de')).toBe('1.234.567')
    expect(formatCount(1.25, { maximumFractionDigits: 1 }, 'en')).toBe('1.3')
  })
})

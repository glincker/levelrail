import { afterEach, describe, expect, it } from 'vitest'
import { setActiveLocale } from './activeLocale'
import { formatRelativeTime } from './relativeTime'

const NOW = Date.parse('2026-12-18T12:00:00Z')

describe('formatRelativeTime', () => {
  afterEach(() => {
    setActiveLocale('en')
  })

  it('follows the active language for past and future', () => {
    setActiveLocale('en')
    expect(formatRelativeTime('2026-12-18T09:00:00Z', NOW)).toBe('3 hours ago')
    expect(formatRelativeTime('2026-12-18T15:00:00Z', NOW)).toBe('in 3 hours')
    setActiveLocale('de')
    expect(formatRelativeTime('2026-12-18T09:00:00Z', NOW)).toBe(
      'vor 3 Stunden',
    )
    expect(formatRelativeTime('2026-12-18T15:00:00Z', NOW)).toBe('in 3 Stunden')
  })
})

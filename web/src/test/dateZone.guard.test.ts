import { afterEach, describe, expect, it } from 'vitest'
import { formatDay } from '../components/certificates/trustedCaDates'
import { setUserTimezone } from '../lib/userPreferences'

const sources = import.meta.glob<string>(
  ['../**/*.{ts,tsx}', '!../lib/**', '!../**/*.test.{ts,tsx}'],
  { eager: true, query: '?raw', import: 'default' },
)

afterEach(() => {
  setUserTimezone('')
})

describe('dates follow the chosen time zone', () => {
  it('has no browser zone date formatting outside lib', () => {
    const offenders = Object.entries(sources)
      .filter(([, src]) => /toLocale(Date|Time)String/.test(src))
      .map(([path]) => path)
    expect(Object.keys(sources).length).toBeGreaterThan(100)
    expect(offenders).toEqual([])
  })

  it('shows the day in the chosen zone', () => {
    setUserTimezone('Pacific/Kiritimati')
    expect(formatDay('2026-01-01T12:00:00Z')).toContain('Jan 2,')
    setUserTimezone('Pacific/Pago_Pago')
    expect(formatDay('2026-01-02T05:00:00Z')).toContain('Jan 1,')
  })
})

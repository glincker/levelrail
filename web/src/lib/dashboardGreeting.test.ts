import { describe, expect, it } from 'vitest'
import { dayPart, deploysSince, greetingName } from './dashboardGreeting'

const at = (hour: number) => new Date(2026, 0, 5, hour, 30)

describe('dashboard greeting', () => {
  it('follows the local hour', () => {
    expect([8, 13, 19, 23, 2].map((h) => dayPart(at(h)))).toEqual([
      'morning',
      'afternoon',
      'evening',
      'late',
      'late',
    ])
  })

  it('falls back to the username before the at sign', () => {
    expect(greetingName('', 'sam@example.com')).toBe('sam')
    expect(greetingName('Sam K', 'sam@example.com')).toBe('Sam K')
  })

  it('counts only deploys since local midnight', () => {
    const attempts = [at(1), new Date(2026, 0, 4, 23)].map((d) => ({
      started_at: d.toISOString(),
    }))
    expect(deploysSince(attempts, at(12).getTime())).toBe(1)
  })
})

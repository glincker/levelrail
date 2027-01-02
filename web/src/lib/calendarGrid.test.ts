import { describe, expect, it } from 'vitest'
import { calendarDays, overlapsDay } from './calendarGrid'

describe('calendarDays', () => {
  it('shows whole Monday-based weeks around the month', () => {
    const days = calendarDays(new Date(2026, 2, 15), 'month')
    expect(days.length % 7).toBe(0)
    expect(days[0]?.getDay()).toBe(1)
    expect(days.some((d) => d.getMonth() === 2 && d.getDate() === 31)).toBe(
      true,
    )
    expect(calendarDays(new Date(2026, 2, 15), 'week')).toHaveLength(7)
  })

  it('counts an event on every day it covers', () => {
    const start = new Date(2026, 2, 1, 22).toISOString()
    const end = new Date(2026, 2, 2, 2).toISOString()
    expect(overlapsDay(start, end, new Date(2026, 2, 2))).toBe(true)
    expect(overlapsDay(start, end, new Date(2026, 2, 3))).toBe(false)
  })
})

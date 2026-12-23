import { describe, expect, it } from 'vitest'
import {
  decimalToMicros,
  hourlyFromMonthly,
  microsToDecimal,
} from './spendMoney'

describe('spendMoney', () => {
  it('parses decimals into whole micros', () => {
    expect(decimalToMicros('12')).toBe(12_000_000)
    expect(decimalToMicros('0.017')).toBe(17_000)
    expect(decimalToMicros('9.36')).toBe(9_360_000)
    expect(decimalToMicros('1e3')).toBeNull()
    expect(decimalToMicros('')).toBeNull()
  })
  it('round trips and derives hourly', () => {
    expect(microsToDecimal(9_360_000)).toBe('9.36')
    expect(microsToDecimal(12_000_000)).toBe('12')
    expect(hourlyFromMonthly(7_300_000)).toBe(10_000)
  })
})

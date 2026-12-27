import { describe, expect, it } from 'vitest'
import { monthlyStorageCost } from './storageCost'

describe('monthlyStorageCost', () => {
  it('prices GiB per month', () => {
    expect(monthlyStorageCost(10 * 1024 ** 3, 0.02)).toBeCloseTo(0.2)
  })
  it('is silent without a price', () => {
    expect(monthlyStorageCost(100, 0)).toBeNull()
    expect(monthlyStorageCost(100, Number.NaN)).toBeNull()
  })
})

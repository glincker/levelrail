import { describe, expect, it } from 'vitest'
import {
  budgetPercent,
  formatMicros,
  parseProviderHub,
  worstBudget,
} from './providerHub'

describe('providerHub', () => {
  it('formats micros without floats in state', () => {
    expect(formatMicros(9_360_000, 'EUR', { locale: 'en-US' })).toBe('€9.36')
    expect(
      formatMicros(17_000, 'EUR', { locale: 'en-US', precise: true }),
    ).toBe('€0.017')
  })

  it('parses a payload with every optional block missing', () => {
    const hub = parseProviderHub({ provider: { id: 'x', name: 'X' } })
    expect(hub.plugin).toBeNull()
    expect(hub.servers.items).toEqual([])
    expect(hub.credential.state).toBe('unknown')
    expect(hub.actions.canAddServer).toBe(false)
    expect(parseProviderHub(null).provider.id).toBe('')
  })

  it('picks the highest used budget and caps the percent', () => {
    const hub = parseProviderHub({
      spend: {
        applicable_budgets: [
          { id: 'a', limit_micros: 100, used_micros: 10, state: 'ok' },
          { id: 'b', limit_micros: 100, used_micros: 250, state: 'blocked' },
        ],
      },
    })
    const worst = worstBudget(hub.spend.budgets)
    expect(worst?.id).toBe('b')
    expect(budgetPercent(worst!)).toBe(100)
  })
})

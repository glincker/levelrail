import { renderHook } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { useBudgetGuidance } from './useBudgetGuidance'

let scopes: object[] = []
vi.mock('@/queries/spendBudgets', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/queries/spendBudgets')>()
  return {
    ...actual,
    useSpendSummary: () => ({ data: actual.parseSpendSummary({ scopes }) }),
  }
})

const size = {
  id: 'cx22',
  name: 'cx22',
  vcpus: 2,
  memory_mb: 4096,
  disk_gb: 40,
  price_monthly: '10',
  currency: 'EUR',
}

function row(over: Record<string, string | boolean>) {
  return {
    budget_id: 'b',
    provider: 'hetzner',
    amount: '100',
    remaining: '5',
    currency: 'EUR',
    state: 'warning',
    enforcement: 'lock',
    ...over,
  }
}

function guide() {
  return renderHook(() => useBudgetGuidance('hetzner', size)).result.current
}

describe('useBudgetGuidance', () => {
  it('blocks a size over a locking budget', () => {
    scopes = [row({})]
    expect(guide().blocked).toBe(true)
  })

  it('only flags a size over a warn budget', () => {
    scopes = [row({ enforcement: 'warn' })]
    expect(guide()).toMatchObject({ blocked: false, over: true })
  })

  it('applies an all-provider budget behind a roomy provider one', () => {
    scopes = [row({ remaining: '90' }), row({ budget_id: 'all', provider: '' })]
    expect(guide()).toMatchObject({ blocked: true, row: { budgetId: 'all' } })
  })

  it('only warns on a budget that does not count this caller', () => {
    scopes = [row({ applies: false, scope_type: 'team' })]
    expect(guide()).toMatchObject({ blocked: false, over: true })
  })

  it('ignores another provider budget', () => {
    scopes = [row({ provider: 'aws' })]
    expect(guide()).toMatchObject({ blocked: false, row: null })
  })
})

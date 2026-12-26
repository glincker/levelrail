import { cleanup, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { CloudSpendCard } from './CloudSpendCard'

vi.mock('../../hooks/useCloudAccountActions', () => ({
  useCloudAccountActions: () => ({ viewSpend: true }),
}))

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe('CloudSpendCard', () => {
  it('shows the month-end forecast and provider budgets', async () => {
    const report = {
      state: 'ok',
      totals: [{ currency: 'USD', amount: 40 }],
      fetched_at: '2026-01-10T00:00:00Z',
      forecast: { currency: 'USD', amount: 130, estimated: true },
      budgets: [
        {
          id: 'b1',
          name: 'team-cap',
          amount: 100,
          currency: 'USD',
          actual_spend: 40,
          forecasted_spend: 130,
        },
      ],
    }
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => {
        await Promise.resolve()
        return new Response(JSON.stringify(report), { status: 200 })
      }),
    )
    renderWithQueryI18n(<CloudSpendCard accountId="a1" />)
    expect(await screen.findByText('Month-end forecast: $130.00')).toBeTruthy()
    expect(screen.getByText('team-cap')).toBeTruthy()
    expect(screen.getByText('$40.00 of $100.00')).toBeTruthy()
    expect(screen.getByText('Forecast to exceed the budget')).toBeTruthy()
  })
})

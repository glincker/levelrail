import '../../test/allI18n'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { UsageDetailsBody } from './UsageDetailsBody'

vi.mock('../FleetUtilizationSummary', () => ({
  FleetUtilizationSummary: () => null,
}))
vi.mock('../FleetResourceChart', () => ({ FleetResourceChart: () => null }))
vi.mock('../TopResourceConsumers', () => ({ TopResourceConsumers: () => null }))
vi.mock('./ReservedUsageCard', () => ({ ReservedUsageCard: () => null }))
vi.mock('./StorageUsageCard', () => ({ StorageUsageCard: () => null }))
vi.mock('./SleepFleetCard', () => ({ SleepFleetCard: () => null }))
vi.mock('./ScopeIndicator', () => ({ InstanceWideLabel: () => null }))

afterEach(() => vi.unstubAllGlobals())

describe('UsageDetailsBody', () => {
  it('shows a failed app list load with a retry', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response('{}', { status: 500 }))),
    )
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    render(
      <QueryClientProvider client={client}>
        <UsageDetailsBody />
      </QueryClientProvider>,
    )
    expect(await screen.findByRole('button', { name: /retry/i })).toBeTruthy()
  })
})

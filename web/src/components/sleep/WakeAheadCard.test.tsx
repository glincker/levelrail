import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../../test/allI18n'
import { WakeAheadCard } from './WakeAheadCard'

function renderCard(status: number, body: unknown) {
  const fetchMock = vi.fn(() =>
    Promise.resolve(new Response(JSON.stringify(body), { status })),
  )
  vi.stubGlobal('fetch', fetchMock)
  const view = render(
    <QueryClientProvider client={new QueryClient()}>
      <AllI18n>
        <WakeAheadCard appName="shop" />
      </AllI18n>
    </QueryClientProvider>,
  )
  return { ...view, fetchMock }
}

describe('WakeAheadCard', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('says how much history is missing', async () => {
    renderCard(200, {
      status: 'not_enough_history',
      timezone: 'UTC',
      recorded_days: 2,
      needed_days: 5,
      windows: [],
    })
    expect(await screen.findByText(/2 of 5 days recorded/)).toBeTruthy()
  })

  it('shows the record of early wakes, and says when there is none', async () => {
    renderCard(200, {
      status: 'no_pattern',
      timezone: 'UTC',
      recorded_days: 20,
      needed_days: 7,
      windows: [],
      proof: {
        hits: 0,
        misses: 0,
        cold_starts_avoided: 0,
        measured_hits: 0,
      },
      fleet_proof: {
        hits: 3,
        misses: 1,
        cold_starts_avoided: 3,
        measured_hits: 2,
        wait_saved_ms: 4500,
      },
    })
    expect(await screen.findByText(/Not enough data yet/)).toBeTruthy()
    expect(screen.getByText(/Used: 3, missed: 1/)).toBeTruthy()
    expect(screen.getByText(/4\.5 sec/)).toBeTruthy()
  })

  it('is hidden when the server has no report', async () => {
    const { container, fetchMock } = renderCard(404, { error: 'not found' })
    await waitFor(() => expect(fetchMock).toHaveBeenCalled())
    expect(container.textContent).toBe('')
  })
})

import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor } from '@testing-library/react'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { CostAnomaliesCard } from './CostAnomaliesCard'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: React.ReactNode }) => (
    <a href="/x">{children}</a>
  ),
}))

afterEach(() => {
  vi.unstubAllGlobals()
})

const body = (anomalies: unknown[]) =>
  new Response(
    JSON.stringify({
      anomalies,
      currency: 'USD',
      multiplier: 3,
      min_amount: 5,
      baseline_days: 14,
      days: 7,
    }),
    { status: 200, headers: { 'Content-Type': 'application/json' } },
  )

describe('CostAnomaliesCard', () => {
  it('shows a row with the driver', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          body([
            {
              key: 'total',
              day: '2026-12-12',
              baseline: 10,
              today: 40,
              ratio: 4,
              driver: 'web',
              driver_delta: 25,
            },
          ]),
        ),
      ),
    )
    renderWithQueryI18n(<CostAnomaliesCard />)
    expect(await screen.findByText('Cost anomalies')).toBeInTheDocument()
    expect(screen.getByText('2026-12-12')).toBeInTheDocument()
    expect(screen.getByText('web')).toBeInTheDocument()
  })

  it('renders nothing when there are none', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(body([]))),
    )
    const { container } = renderWithQueryI18n(<CostAnomaliesCard />)
    await new Promise((r) => setTimeout(r, 50))
    expect(container).toBeEmptyDOMElement()
  })

  it('says it failed to load and retries', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(
        new Response(JSON.stringify({ error: 'boom' }), { status: 500 }),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(<CostAnomaliesCard />)

    const retry = await screen.findByRole('button', { name: 'Retry' })
    const before = fetchMock.mock.calls.length
    fireEvent.click(retry)
    await waitFor(() =>
      expect(fetchMock.mock.calls.length).toBeGreaterThan(before),
    )
  })
})

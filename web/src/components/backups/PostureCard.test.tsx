import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import '../../i18n'
import { PostureCard } from './PostureCard'

function stub(summary: Record<string, number>, targets = { rpo: 0, rto: 0 }) {
  const fetchMock = vi.fn(() =>
    Promise.resolve(
      new Response(
        JSON.stringify({
          generated_at: '2026-12-06T10:00:00Z',
          summary,
          restore_bytes_per_second: 0,
          target_rpo_hours: targets.rpo,
          target_rto_minutes: targets.rto,
        }),
      ),
    ),
  )
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

function renderCard() {
  render(
    <QueryClientProvider client={new QueryClient()}>
      <PostureCard />
    </QueryClientProvider>,
  )
}

describe('PostureCard', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('shows measured RPO and RTO and the resources over target', async () => {
    const fetchMock = stub({
      total: 3,
      ok: 1,
      over_target: 2,
      no_data: 0,
      unprotected: 1,
      worst_rpo_seconds: 7200,
      worst_rto_seconds: 120,
    })
    renderCard()
    expect(await screen.findByText('2h')).toBeInTheDocument()
    expect(screen.getByText('2m')).toBeInTheDocument()
    expect(
      screen.getByText('2 resources are over their target'),
    ).toBeInTheDocument()
    expect(screen.getByText('1 resource has no backup')).toBeInTheDocument()
    expect(fetchMock).toHaveBeenCalledTimes(1)
  })

  it('says not measured when nothing has run and hints at targets', async () => {
    stub({ total: 0, ok: 0, over_target: 0, no_data: 0, unprotected: 0 })
    renderCard()
    expect(await screen.findAllByText('Not measured yet')).toHaveLength(2)
    expect(screen.getByText(/backups.target_rpo_hours/)).toBeInTheDocument()
  })
})

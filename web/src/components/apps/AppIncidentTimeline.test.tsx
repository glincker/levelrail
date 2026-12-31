import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { ReactNode } from 'react'
import '../../i18n'
import { AppIncidentTimeline } from './AppIncidentTimeline'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ to, children }: { to: string; children?: ReactNode }) => (
    <a href={to}>{children}</a>
  ),
}))
vi.mock('../overview/useDiagnosisShown', () => ({
  useDiagnosisShown: () => false,
}))

function renderTimeline() {
  render(
    <QueryClientProvider
      client={
        new QueryClient({ defaultOptions: { queries: { retry: false } } })
      }
    >
      <AppIncidentTimeline appName="web" />
    </QueryClientProvider>,
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('AppIncidentTimeline', () => {
  it('offers a retry when the timeline fails to load', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(
        new Response(JSON.stringify({ error: 'boom' }), { status: 500 }),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderTimeline()
    const retry = await screen.findByRole('button', { name: 'Retry' })
    const before = fetchMock.mock.calls.length
    fireEvent.click(retry)
    await waitFor(() =>
      expect(fetchMock.mock.calls.length).toBeGreaterThan(before),
    )
  })

  it('links a deploy cause to the deploys', async () => {
    const cause = {
      at: '2026-01-01T00:00:00Z',
      source: 'deploy',
      title: 'Deploy failed',
    }
    vi.stubGlobal('fetch', () =>
      Promise.resolve(
        new Response(
          JSON.stringify({
            app: 'web',
            entries: [cause],
            probable_cause: cause,
          }),
        ),
      ),
    )
    renderTimeline()
    const link = await screen.findByRole('link', { name: 'View deploys' })
    expect(link.getAttribute('href')).toBe('/apps/$name/deploys')
  })
})

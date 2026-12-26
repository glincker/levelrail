import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { RequestMetricsSection } from './RequestMetricsSection'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import inboxEn from '../locales/en/inbox.json'

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('RequestMetricsSection', () => {
  it('retries when the request charts fail to load', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(
        new Response(JSON.stringify({ error: 'series offline' }), {
          status: 500,
          headers: { 'Content-Type': 'application/json' },
        }),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(
      <RequestMetricsSection
        appName="web"
        range={{ from: new Date(0), to: new Date(60_000) }}
        markers={[]}
      />,
    )

    expect(await screen.findByRole('alert')).toHaveTextContent('series offline')
    const before = fetchMock.mock.calls.length
    await userEvent.click(screen.getByRole('button', { name: inboxEn.retry }))
    expect(fetchMock.mock.calls.length).toBeGreaterThan(before)
  })
})

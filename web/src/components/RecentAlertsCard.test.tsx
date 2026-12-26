import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { RecentAlertsCard } from './RecentAlertsCard'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import inboxEn from '../locales/en/inbox.json'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: React.ReactNode }) => (
    <a href="#alerts">{children}</a>
  ),
}))

function fail(status: number) {
  return vi.fn(() =>
    Promise.resolve(
      new Response(JSON.stringify({ error: 'history store offline' }), {
        status,
        headers: { 'Content-Type': 'application/json' },
      }),
    ),
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('RecentAlertsCard load failure', () => {
  it('shows the failure and retries', async () => {
    const fetchMock = fail(500)
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(<RecentAlertsCard />)

    expect(await screen.findByRole('alert')).toHaveTextContent(
      'history store offline',
    )
    const before = fetchMock.mock.calls.length
    await userEvent.click(screen.getByRole('button', { name: inboxEn.retry }))
    expect(fetchMock.mock.calls.length).toBeGreaterThan(before)
  })

  it('stays hidden when alerting is unavailable', async () => {
    const fetchMock = fail(503)
    vi.stubGlobal('fetch', fetchMock)
    const { container } = renderWithQueryI18n(<RecentAlertsCard />)

    await vi.waitFor(() => {
      expect(fetchMock).toHaveBeenCalled()
    })
    expect(container.querySelector('[role="alert"]')).toBeNull()
  })
})

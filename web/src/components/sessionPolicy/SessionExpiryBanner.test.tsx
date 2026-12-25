import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { jsonResponse } from '@/test/newAppFixtures'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { nextStatusRead, type SessionStatus } from '@/queries/sessionStatus'
import { SessionExpiryBanner } from './SessionExpiryBanner'

vi.mock('@/queries/auth', () => ({
  useLogout: () => ({ mutate: vi.fn(), isPending: false }),
}))

const NOW = Date.UTC(2026, 0, 1, 12)

function status(leftMs: number, extra: Partial<SessionStatus> = {}) {
  const ends = new Date(NOW + leftMs).toISOString()
  return {
    server_time: new Date(NOW).toISOString(),
    ends_at: ends,
    reason: 'idle',
    expires_at: ends,
    notice_seconds: 300,
    remembered: false,
    can_extend: true,
    ...extra,
  } satisfies SessionStatus
}

function setup(first: SessionStatus) {
  const fetchMock = vi.fn((_url: string, init?: RequestInit) =>
    Promise.resolve(
      jsonResponse(init?.method === 'POST' ? status(3_600_000) : first),
    ),
  )
  vi.stubGlobal('fetch', fetchMock)
  renderWithQueryI18n(<SessionExpiryBanner />)
  return fetchMock
}

afterEach(() => vi.unstubAllGlobals())

describe('SessionExpiryBanner', () => {
  it('extends an idle session and goes away', async () => {
    setup(status(120_000))
    await userEvent.click(
      await screen.findByRole('button', { name: 'Stay signed in' }),
    )
    await waitFor(() =>
      expect(screen.queryByRole('alert')).not.toBeInTheDocument(),
    )
  })

  it('never offers to stay past the maximum lifetime', async () => {
    setup(status(120_000, { reason: 'lifetime', can_extend: false }))
    expect(await screen.findByRole('alert')).toHaveTextContent('maximum length')
    expect(
      screen.queryByRole('button', { name: 'Stay signed in' }),
    ).not.toBeInTheDocument()
  })

  it('stays quiet until the notice is due and reads again right then', async () => {
    const early = status(400_000)
    const fetchMock = setup(early)
    await waitFor(() => expect(fetchMock).toHaveBeenCalled())
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
    expect(nextStatusRead(early)).toBe(100_000)
  })
})

import type { ReactNode } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor } from '@testing-library/react'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { SessionsPanel } from './SessionsPanel'

vi.mock('../../hooks/useIsRoot', () => ({ useIsRoot: () => false }))
vi.mock('@tanstack/react-router', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@tanstack/react-router')>()),
  Link: ({ children }: { children: ReactNode }) => <a>{children}</a>,
}))

const DATA = {
  user_id: 'u1',
  self: true,
  sessions: [],
  trusted_devices: [
    {
      id: 'd1',
      label: 'Firefox on Linux',
      ip: '10.0.0.1',
      last_used_at: '2026-10-01T00:00:00Z',
      current: false,
    },
  ],
  tokens: [],
}

describe('SessionsPanel', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('says which tokens never expire and when browsers stop being trusted', async () => {
    const data = {
      ...DATA,
      trusted_devices: [
        { ...DATA.trusted_devices[0], expires_at: '2026-11-01T00:00:00Z' },
      ],
      tokens: [{ id: 't1', name: 'ci', abilities: ['read'] }],
    }
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response(JSON.stringify(data)))),
    )
    renderWithQueryI18n(<SessionsPanel />)

    expect(await screen.findByText(/Never expires/)).toBeInTheDocument()
    expect(screen.getByText(/10\.0\.0\.1.*Expires /)).toBeInTheDocument()
  })

  it('offers a retry when sessions cannot load', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(Response.json({ error: 'boom' }, { status: 500 })),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(<SessionsPanel />)

    fireEvent.click(await screen.findByRole('button', { name: 'Retry' }))
    await waitFor(() => expect(fetchMock.mock.calls.length).toBeGreaterThan(1))
  })

  it('asks before removing a trusted browser', async () => {
    const fetchMock = vi.fn((_url: string, init?: RequestInit) =>
      Promise.resolve(
        init?.method === 'DELETE'
          ? new Response(null, { status: 204 })
          : new Response(JSON.stringify(DATA)),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    const deletes = () =>
      fetchMock.mock.calls.filter(([, init]) => init?.method === 'DELETE')
    renderWithQueryI18n(<SessionsPanel />)

    fireEvent.click(await screen.findByRole('button', { name: 'Remove' }))
    await screen.findByText('Remove Firefox on Linux?')
    expect(deletes()).toHaveLength(0)

    fireEvent.click(screen.getByRole('button', { name: 'Remove' }))
    await waitFor(() => expect(deletes()).toHaveLength(1))
  })
})

import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { InvitesTable } from './InvitesTable'
import { renderWithQueryI18n } from '@/test/renderWithQuery'

const INVITE = {
  id: 'inv_1',
  email: 'sam@example.com',
  role: 'viewer',
  abilities: ['read' as const],
  created_at: '2026-09-01T10:00:00Z',
  expires_at: '2026-09-08T10:00:00Z',
  expired: true,
}

function stubFetch(createStatus: number) {
  const calls: { method: string; url: string; body?: unknown }[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      const method = init?.method ?? 'GET'
      calls.push({
        method,
        url,
        body: init?.body ? JSON.parse(init.body as string) : undefined,
      })
      const status = method === 'POST' ? createStatus : 204
      return Promise.resolve({
        ok: status < 300,
        status,
        json: () => Promise.resolve({ error: 'mail is down' }),
      } as unknown as Response)
    }),
  )
  return calls
}

async function chooseNewLink() {
  const user = userEvent.setup()
  renderWithQueryI18n(<InvitesTable invites={[INVITE]} links={{}} isRoot />)
  await user.click(screen.getByRole('button', { name: /sam@example.com/ }))
  await user.click(await screen.findByText('New link'))
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('InvitesTable new link', () => {
  it('revokes, then creates with the same role, and reports a failure', async () => {
    const calls = stubFetch(500)
    await chooseNewLink()

    expect(
      await screen.findByText(/old invite for sam@example.com is revoked/),
    ).toBeInTheDocument()
    expect(calls).toEqual([
      { method: 'DELETE', url: '/api/v1/invites/inv_1', body: undefined },
      {
        method: 'POST',
        url: '/api/v1/invites',
        body: { email: 'sam@example.com', role: 'viewer' },
      },
    ])
  })
})

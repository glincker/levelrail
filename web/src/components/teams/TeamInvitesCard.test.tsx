import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen } from '@testing-library/react'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { TeamInvitesCard } from './TeamInvitesCard'

afterEach(() => vi.unstubAllGlobals())

const team = {
  id: 't1',
  name: 'Platform',
  default: false,
  role: 'owner',
  member_count: 1,
  created_at: '2026-12-01T00:00:00Z',
} as const

describe('TeamInvitesCard expiry', () => {
  it('shows the expiry of a pending invite', async () => {
    const invite = {
      id: 'i1',
      team_id: 't1',
      email: 'new@example.com',
      role: 'developer',
      created_at: '2026-12-10T12:00:00Z',
      expires_at: '2027-03-15T12:00:00Z',
      status: 'pending',
    }
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(
          new Response(
            JSON.stringify(url.includes('/invites') ? [invite] : []),
            {
              status: 200,
              headers: { 'Content-Type': 'application/json' },
            },
          ),
        ),
      ),
    )
    renderWithQueryI18n(<TeamInvitesCard team={team} root={false} />)
    expect((await screen.findAllByText(/2027/)).length).toBeGreaterThan(0)
  })

  it('renews an expired invite with the same terms and no mail claim', async () => {
    const invite = {
      id: 'i2',
      team_id: 't1',
      email: 'old@example.com',
      role: 'viewer',
      created_at: '2026-12-01T12:00:00Z',
      expires_at: '2026-12-02T12:00:00Z',
      status: 'expired',
      project_ids: ['p1'],
    }
    const fetchMock = vi.fn((url: string, init?: RequestInit) =>
      Promise.resolve(
        new Response(
          JSON.stringify(
            init?.method === 'POST'
              ? { ...invite, status: 'pending', link: '/accept#token=x' }
              : url.includes('/invites')
                ? [invite]
                : [],
          ),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        ),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(<TeamInvitesCard team={team} root={false} />)
    fireEvent.click(
      (await screen.findAllByRole('button', { name: 'New link' }))[0]!,
    )
    expect(await screen.findByText(/Send this link yourself/)).toBeTruthy()
    const post = fetchMock.mock.calls.find((c) => c[1]?.method === 'POST')
    expect(JSON.parse(post?.[1]?.body as string)).toEqual({
      email: 'old@example.com',
      role: 'viewer',
      expires_in_hours: 24,
      project_ids: ['p1'],
    })
    expect(fetchMock.mock.calls.some((c) => c[1]?.method === 'DELETE')).toBe(
      false,
    )
  })

  it('explains the picked role and asks before revoking', async () => {
    const invite = {
      id: 'i1',
      team_id: 't1',
      email: 'new@example.com',
      role: 'developer',
      created_at: '2026-12-10T12:00:00Z',
      expires_at: '2027-03-15T12:00:00Z',
      status: 'pending',
    }
    const fetchMock = vi.fn<
      (url: string, init?: RequestInit) => Promise<Response>
    >((url) =>
      Promise.resolve(
        new Response(JSON.stringify(url.includes('/invites') ? [invite] : []), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        }),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(<TeamInvitesCard team={team} root={false} />)
    expect(screen.getByText(/except in protected environments/)).toBeTruthy()
    fireEvent.click(
      (await screen.findAllByRole('button', { name: 'Revoke' }))[0]!,
    )
    expect(await screen.findByText('Revoke this invitation?')).toBeTruthy()
    expect(fetchMock.mock.calls.some((c) => c[1]?.method === 'DELETE')).toBe(
      false,
    )
  })
})

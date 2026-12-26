import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { TeamMembersCard } from './TeamMembersCard'

const me = vi.hoisted(() => ({ value: null as string | null }))
vi.mock('../../hooks/useAuthUsername', () => ({
  useAuthUsername: () => me.value,
}))

afterEach(() => {
  me.value = null
  vi.unstubAllGlobals()
})

const json = (body: unknown) =>
  new Response(JSON.stringify(body), {
    status: 200,
    headers: { 'Content-Type': 'application/json' },
  })

const team = {
  id: 't1',
  name: 'Platform',
  default: false,
  role: 'owner',
  member_count: 2,
  created_at: '2026-12-01T00:00:00Z',
} as const

const members = [
  {
    user_id: 'u2',
    email: 'dev@example.com',
    display_name: 'Dev',
    role: 'developer',
  },
]

describe('TeamMembersCard transfer', () => {
  it('asks for confirmation before posting the transfer', async () => {
    const calls: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        calls.push(`${init?.method ?? 'GET'} ${url}`)
        return Promise.resolve(json(url.endsWith('/members') ? members : {}))
      }),
    )
    renderWithQueryI18n(<TeamMembersCard team={team} root={false} />)
    fireEvent.click(await screen.findByRole('button', { name: 'Make owner' }))
    expect(calls.some((c) => c.includes('/transfer'))).toBe(false)
    fireEvent.click(
      await screen.findByRole('button', { name: 'Transfer ownership' }),
    )
    await waitFor(() =>
      expect(
        calls.some((c) => c.startsWith('POST') && c.includes('/transfer')),
      ).toBe(true),
    )
  })
})

describe('TeamMembersCard role change', () => {
  it('sends nothing until the new role is confirmed', async () => {
    const calls: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        calls.push(`${init?.method ?? 'GET'} ${url}`)
        return Promise.resolve(json(url.endsWith('/members') ? members : {}))
      }),
    )
    const user = userEvent.setup()
    renderWithQueryI18n(<TeamMembersCard team={team} root={false} />)
    await user.click(
      await screen.findByRole('combobox', {
        name: 'Role for dev@example.com',
      }),
    )
    await user.click(await screen.findByRole('option', { name: 'Viewer' }))
    expect(calls.filter((c) => !c.startsWith('GET'))).toEqual([])
    await user.click(screen.getByRole('button', { name: 'Change role' }))
    await waitFor(() =>
      expect(calls.filter((c) => !c.startsWith('GET'))).toHaveLength(1),
    )
  })
})

describe('TeamMembersCard leave', () => {
  it('offers no leave button to someone who is not a member', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(json(members))),
    )
    renderWithQueryI18n(<TeamMembersCard team={team} root />)
    await screen.findAllByText('dev@example.com')
    expect(screen.queryByRole('button', { name: /leave/i })).toBeNull()
  })

  it('offers it to a member', async () => {
    me.value = 'dev@example.com'
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(json(members))),
    )
    renderWithQueryI18n(<TeamMembersCard team={team} root={false} />)
    expect(
      await screen.findByRole('button', { name: 'Leave team' }),
    ).toBeInTheDocument()
  })
})

describe('TeamMembersCard search', () => {
  it('narrows the list by email and says when nothing matches', async () => {
    const many = [
      ...members,
      {
        user_id: 'u3',
        email: 'ops@example.com',
        display_name: 'Ops',
        role: 'admin',
      },
    ]
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(json(many))),
    )
    renderWithQueryI18n(<TeamMembersCard team={team} root={false} />)
    const search = await screen.findByRole('searchbox')
    fireEvent.change(search, { target: { value: 'ops' } })
    expect(screen.queryByText('dev@example.com')).toBeNull()
    expect(screen.getAllByText('ops@example.com').length).toBeGreaterThan(0)
    fireEvent.change(search, { target: { value: 'nobody' } })
    expect(screen.getByRole('status').textContent).toBe(
      'No member matches this filter.',
    )
  })
})

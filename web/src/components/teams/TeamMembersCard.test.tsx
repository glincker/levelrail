import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor } from '@testing-library/react'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { TeamMembersCard } from './TeamMembersCard'

afterEach(() => vi.unstubAllGlobals())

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

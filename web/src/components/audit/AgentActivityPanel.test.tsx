import type { ReactNode } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import AgentActivityPanel from './AgentActivityPanel'

vi.mock('@tanstack/react-router', async (orig) => ({
  ...(await orig<typeof import('@tanstack/react-router')>()),
  Link: ({ children }: { children?: ReactNode }) => <a href="/">{children}</a>,
}))

function row(n: number) {
  return {
    id: `aud_${n}`,
    actor_type: 'token',
    actor_id: 't1',
    actor_name: 'bot',
    ability: 'deploy',
    method: 'POST',
    path: `/api/v1/apps/a${n}/deploy`,
    status_code: 200,
    remote_addr: '',
    created_at: `2026-12-18T00:00:${String(n % 60).padStart(2, '0')}Z`,
    client_kind: 'mcp',
  }
}

function json(body: unknown, status = 200) {
  return Promise.resolve(
    new Response(JSON.stringify(body), {
      status,
      headers: { 'Content-Type': 'application/json' },
    }),
  )
}

afterEach(() => {
  vi.restoreAllMocks()
})

describe('AgentActivityPanel', () => {
  it('shows a load failure instead of an empty list', async () => {
    vi.spyOn(globalThis, 'fetch').mockImplementation(() =>
      json({ error: 'store is down' }, 500),
    )
    renderWithQueryI18n(<AgentActivityPanel />)
    expect(await screen.findByRole('button', { name: /retry/i })).toBeVisible()
    expect(screen.queryByText('No agent activity')).not.toBeInTheDocument()
  })

  it('loads older rows from the last row cursor', async () => {
    const full = Array.from({ length: 200 }, (_, i) => row(i))
    const fetchMock = vi
      .spyOn(globalThis, 'fetch')
      .mockImplementation((input) => {
        const url = input instanceof Request ? input.url : input.toString()
        if (url.includes('deploy-approvals')) return json([])
        return json(url.includes('before=') ? [row(500)] : full)
      })
    renderWithQueryI18n(<AgentActivityPanel />)
    await userEvent.click(
      await screen.findByRole('button', { name: 'Load older entries' }),
    )
    await vi.waitFor(() => {
      expect(
        screen.queryByRole('button', { name: 'Load older entries' }),
      ).not.toBeInTheDocument()
    })
    expect(
      fetchMock.mock.calls.some(([u]) =>
        (u instanceof Request ? u.url : u.toString()).includes(
          `before=${encodeURIComponent(row(199).created_at)}`,
        ),
      ),
    ).toBe(true)
  })
})

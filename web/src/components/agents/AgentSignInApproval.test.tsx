import '../../i18n'
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderInRouter } from '@/test/renderInRouter'
import { AgentSignInApproval } from './AgentSignInApproval'

const review = {
  request: {
    id: 'asr_1',
    name: 'coder',
    client_kind: 'codex',
    requested_abilities: ['read', 'deploy'],
    requester_ip: '192.0.2.1',
    user_agent: 'codex-cli',
    ip_mismatch: true,
    created_at: '2026-12-06T10:00:00Z',
    expires_at: '2026-12-06T10:10:00Z',
  },
  grantable_abilities: ['read', 'write'],
  default_days: 30,
  max_days: 90,
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('AgentSignInApproval', () => {
  it('shows the request, grants read only by default and approves', async () => {
    const calls: { url: string; body?: string }[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        calls.push({ url, body: init?.body as string | undefined })
        if (init?.method === 'POST') {
          return Promise.resolve(new Response(null, { status: 204 }))
        }
        return Promise.resolve(Response.json(review))
      }),
    )
    await renderInRouter(<AgentSignInApproval initialCode="bcdf-ghjk" />)
    expect(await screen.findByText('coder')).toBeTruthy()
    expect(screen.getByText('self declared')).toBeTruthy()
    expect(screen.getByText(/different network/)).toBeTruthy()
    expect(screen.queryByText('deploy', { selector: 'code' })).toBeNull()
    expect(calls[0]?.url).toBe('/api/v1/agents/sign-in/requests/BCDFGHJK')

    await userEvent.click(screen.getByRole('button', { name: 'Approve agent' }))
    await waitFor(() => {
      expect(screen.getByText(/Approved\./)).toBeTruthy()
    })
    const post = calls.find((c) => c.url.endsWith('/approve'))
    expect(post?.url).toBe('/api/v1/agents/sign-in/requests/BCDFGHJK/approve')
    expect(JSON.parse(post?.body ?? '{}')).toEqual({
      abilities: ['read'],
      expires_in_days: 30,
    })
  })

  it('shows the server refusal for an unknown code', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          Response.json(
            { error: 'no waiting AI agent sign-in request has this code' },
            { status: 404 },
          ),
        ),
      ),
    )
    await renderInRouter(<AgentSignInApproval />)
    await userEvent.type(
      screen.getByLabelText('Code from the agent'),
      'ZZZZ-ZZZZ',
    )
    await userEvent.click(screen.getByRole('button', { name: 'Check code' }))
    expect(await screen.findByText(/no waiting AI agent/)).toBeTruthy()
  })
})

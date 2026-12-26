import '../../i18n'
import { render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AgentTokensCard } from './AgentTokensCard'
import { AgentSignInApproval } from './AgentSignInApproval'
import { createTestQueryClient } from '@/test/testQueryClient'
import { renderInRouter } from '@/test/renderInRouter'

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('agent access expiry', () => {
  it('does not call a lapsed agent token active', () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(Response.json({ settings: [] }))),
    )
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <AgentTokensCard
          tokens={[
            {
              id: '1',
              name: 'tok-1',
              abilities: ['read'],
              agent: { name: 'Old bot' },
              created_at: '2020-01-01T00:00:00Z',
              expires_at: '2020-02-01T00:00:00Z',
            },
          ]}
        />
      </QueryClientProvider>,
    )
    expect(screen.queryByText('Active')).toBeNull()
    expect(screen.getAllByText('Expired').length).toBeGreaterThan(0)
  })

  it('shows when the sign-in code runs out', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          Response.json({
            request: {
              id: 'asr_1',
              name: 'coder',
              client_kind: 'codex',
              requested_abilities: [],
              requester_ip: '192.0.2.1',
              user_agent: 'codex-cli',
              ip_mismatch: false,
              created_at: '2026-12-06T10:00:00Z',
              expires_at: '2026-12-06T10:10:00Z',
            },
            grantable_abilities: ['read'],
            default_days: 30,
            max_days: 90,
          }),
        ),
      ),
    )
    await renderInRouter(<AgentSignInApproval initialCode="bcdf-ghjk" />)
    expect(await screen.findByText('Code expires')).toBeTruthy()
  })
})

import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { agentConnectCommand } from '../../lib/agentNextStep'
import type { AgentIdentity } from '../../queries/agentIdentities'
import { renderInRouter } from '@/test/renderInRouter'
import { AgentIdentityRow } from './AgentIdentityRow'
// Sets react-i18next's instance, so it must stay after the component imports.
import '@/test/allI18n'

const agent: AgentIdentity = {
  id: 'agt_1',
  owner_user_id: 'u1',
  name: 'Builder',
  client_kind: 'claude-code',
  client_verified: false,
  status: 'active',
  abilities: ['read', 'deploy'],
  effective_abilities: ['read', 'deploy'],
  production_requested: true,
  created_at: '2026-12-01T00:00:00Z',
  expires_at: '2027-01-01T00:00:00Z',
}

function row(userId: string, isAdmin: boolean) {
  return (
    <ul>
      <AgentIdentityRow
        agent={agent}
        ownerName="owner@example.com"
        viewer={{ userId, isAdmin }}
        cli="cli"
        apiURL="http://example.test"
      />
    </ul>
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('AgentIdentityRow', () => {
  it('never offers production approval to the owner', async () => {
    await renderInRouter(row('u1', true))
    expect(await screen.findByText('Builder')).toBeTruthy()
    expect(
      screen.queryByRole('button', { name: 'Approve production' }),
    ).toBeNull()
    expect(screen.getByRole('button', { name: 'New token' })).toBeTruthy()
  })

  it('lets a second admin approve and shows a refused resume', async () => {
    vi.stubGlobal(
      'fetch',
      // Only the mutation is refused; reads such as the budget stay pending.
      vi.fn((_url: string, init?: RequestInit) =>
        init?.method && init.method !== 'GET'
          ? Promise.resolve(
              Response.json(
                { error: 'only an administrator' },
                { status: 403 },
              ),
            )
          : new Promise<Response>(() => {}),
      ),
    )
    await renderInRouter(row('u2', true))
    expect(
      await screen.findByRole('button', { name: 'Approve production' }),
    ).toBeTruthy()
    expect(screen.queryByRole('button', { name: 'New token' })).toBeNull()
    await userEvent.click(screen.getByRole('button', { name: 'Suspend' }))
    expect(await screen.findByText('only an administrator')).toBeTruthy()
  })
})

describe('agentConnectCommand', () => {
  it('uses mcp add only for clients the CLI can configure', () => {
    expect(agentConnectCommand('cli', 'codex')).toContain('cli mcp add codex')
    expect(agentConnectCommand('cli', 'grok')).toBe('cli whoami')
  })
})

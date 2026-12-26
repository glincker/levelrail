import { render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { QueryClientProvider } from '@tanstack/react-query'
import { ConnectedClientsCard } from './ConnectedClientsCard'
import { createTestQueryClient } from '@/test/testQueryClient'

vi.mock('./useConnectedClientsEnabled', () => ({
  useConnectedClientsEnabled: () => true,
}))

describe('ConnectedClientsCard', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('shows the MCP address a client has to be given', () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(Response.json([]))),
    )
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <ConnectedClientsCard />
      </QueryClientProvider>,
    )
    expect(
      screen.getByRole('group', { name: 'clients.serverUrl' }).textContent,
    ).toContain(`${window.location.origin}/mcp`)
  })

  it('says what each client may read', async () => {
    const client = {
      id: 'mcp_1',
      name: 'Desk',
      redirect_uris: ['https://client.example/cb'],
      scopes: ['mcp:read', 'mcp:read:sensitive'],
      created_at: '2026-12-01T00:00:00Z',
    }
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(Response.json([client]))),
    )
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <ConnectedClientsCard />
      </QueryClientProvider>,
    )
    expect(
      await screen.findByText('scopes.read, scopes.sensitive'),
    ).toBeTruthy()
  })
})

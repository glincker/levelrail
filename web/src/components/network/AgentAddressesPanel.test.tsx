import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor } from '@testing-library/react'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import AgentAddressesPanel from './AgentAddressesPanel'

vi.mock('../../hooks/useIsRoot', () => ({
  useRootAnswer: () => ({ root: true }),
}))

afterEach(() => vi.unstubAllGlobals())

vi.mock('../../hooks/useBrand', () => ({ useBrand: () => ({ DocsURL: '' }) }))

const list = {
  current: 'cp.example.com',
  target: 'cp.example.com:9443',
  env_var: 'APP_CONTROL_PLANE_ADDR',
  old: [
    {
      address: '203.0.113.10',
      using: ['alpha'],
      unclear: ['beta'],
      confirm: 'c0nf',
    },
  ],
  servers: [
    {
      id: 'a',
      name: 'alpha',
      state: 'old',
      address: '203.0.113.10',
      command: 'sudo move-it',
    },
    { id: 'b', name: 'beta', state: 'offline' },
  ],
}

describe('AgentAddressesPanel', () => {
  it('names the servers and sends the confirmation that was shown', async () => {
    const fetchMock = vi.fn<
      (url: string, init?: RequestInit) => Promise<Response>
    >(() => Promise.resolve(Response.json(list)))
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(<AgentAddressesPanel agentAddr="cp.example.com:9443" />)
    expect(
      await screen.findByText(/1 server still uses 203\.0\.113\.10/),
    ).toBeInTheDocument()
    expect(screen.getByText('It has never connected.')).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'Forget 203.0.113.10' }))
    fireEvent.click(
      await screen.findByRole('button', { name: 'Forget anyway' }),
    )
    await waitFor(() =>
      expect(fetchMock).toHaveBeenCalledWith(
        '/api/v1/mesh/agent-addresses/203.0.113.10?confirm=c0nf',
        expect.objectContaining({ method: 'DELETE' }),
      ),
    )
  })

  it('shows the new names after a refusal and confirms those', async () => {
    const newer = {
      ...list,
      old: [{ ...list.old[0], using: ['alpha', 'gamma'], confirm: 'n3w' }],
    }
    let refused = false
    const fetchMock = vi.fn((_url: string, init?: RequestInit) => {
      if (init?.method === 'DELETE' && !refused) {
        refused = true
        return Promise.resolve(
          Response.json({ error: 'the list changed' }, { status: 409 }),
        )
      }
      return Promise.resolve(Response.json(refused ? newer : list))
    })
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(<AgentAddressesPanel agentAddr="cp.example.com:9443" />)
    fireEvent.click(
      await screen.findByRole('button', { name: 'Forget 203.0.113.10' }),
    )
    fireEvent.click(
      await screen.findByRole('button', { name: 'Forget anyway' }),
    )
    expect(await screen.findByText('gamma')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Forget anyway' }))
    await waitFor(() =>
      expect(fetchMock).toHaveBeenCalledWith(
        '/api/v1/mesh/agent-addresses/203.0.113.10?confirm=n3w',
        expect.objectContaining({ method: 'DELETE' }),
      ),
    )
  })
})

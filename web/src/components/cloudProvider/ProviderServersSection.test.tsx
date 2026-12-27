import { screen, waitFor } from '@testing-library/react'
import { QueryClient } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { CLOUD_PROVIDERS } from '../../lib/cloudProviderBrand'
import nodeRetireEn from '../../locales/en/nodeRetire.json'
import { nodeProvisionKeys } from '../../queries/nodeProvision'
import { renderInRouter } from '../../test/renderInRouter'
import { ProviderServersSection } from './ProviderServersSection'
import { useProviderLabels } from './useProviderLabels'

vi.mock('../nodes/DestroyServerAction', () => ({
  DestroyServerAction: ({ nodeId }: { nodeId: string }) => (
    <button type="button">destroy {nodeId}</button>
  ),
}))

function Section() {
  const labels = useProviderLabels('digitalocean')
  return (
    <ProviderServersSection
      provider={CLOUD_PROVIDERS.digitalocean}
      resource={{ provider: 'digitalocean', has_token: true }}
      labels={labels}
      connection={{
        openConnect: () => undefined,
        askDisconnect: () => undefined,
        dialogs: null,
      }}
    />
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('ProviderServersSection', () => {
  it('offers to remove a failed attempt that has no node', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => new Promise<Response>(() => undefined)),
    )
    const client = new QueryClient()
    client.setQueryData(nodeProvisionKeys.list(), [
      {
        id: 'np_2',
        provider: 'digitalocean',
        region: 'fra1',
        size: 's',
        name: 'edge-2',
        role: 'general',
        status: 'failed',
        failure_reason: 'no capacity',
        created_at: '2026-11-16T00:00:00Z',
        updated_at: '2026-11-16T00:00:00Z',
      },
    ])
    await renderInRouter(<Section />, client)
    expect(screen.getByText('no capacity')).toBeTruthy()
    expect(
      screen.getByRole('button', { name: nodeRetireEn.cloudBill.remove }),
    ).toBeTruthy()
  })

  it.each([true, false])(
    'shows a load error and keeps cached rows (cached: %s)',
    async (cached) => {
      let fail: (res: Response) => void = () => undefined
      const fetchMock = vi.fn(
        () =>
          new Promise<Response>((resolve) => {
            fail = resolve
          }),
      )
      vi.stubGlobal('fetch', fetchMock)
      const client = new QueryClient({
        defaultOptions: { queries: { retry: false } },
      })
      if (cached) {
        client.setQueryData(nodeProvisionKeys.list(), [
          {
            id: 'np_1',
            provider: 'digitalocean',
            region: 'fra1',
            size: 's',
            name: 'edge-1',
            role: 'general',
            status: 'ready',
            node_id: 'n1',
            created_at: '2026-11-16T00:00:00Z',
            updated_at: '2026-11-16T00:00:00Z',
          },
        ])
      }
      await renderInRouter(<Section />, client)
      await waitFor(() => {
        expect(fetchMock).toHaveBeenCalled()
      })
      const action = screen.queryByText('destroy n1')
      expect(action !== null).toBe(cached)

      fail(new Response(JSON.stringify({ error: 'boom' }), { status: 500 }))
      expect(await screen.findByText(/boom/)).toBeTruthy()
      // The same element, so an open dialog in the row was not unmounted.
      expect(screen.queryByText('destroy n1')).toBe(action)
    },
  )
})

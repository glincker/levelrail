import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { nodeProvisionKeys } from '../../queries/nodeProvision'
import { NodesI18n } from '../../test/nodesI18n'
import type { NodeResource } from '../../types/nodeDetail'
import type {
  NodeProvisionResource,
  ServerLifecycle,
  ServerLifecycleState,
} from '../../types/nodeProvision'
import { CordonNodeDialog } from '../CordonNodeDialog'
import {
  NodeDeleteNotice,
  NodeLifecycleChip,
  UnsettledServersCard,
} from './ServerLifecycle'
// Sets react-i18next's instance, so it must stay after the component imports.
import '@/test/allI18n'

function server(name: string, lifecycle: ServerLifecycle) {
  return {
    id: `npv_${name}`,
    name,
    provider: 'hetzner',
    region: 'fsn1',
    size: 'cx22',
    role: 'general',
    status: 'failed',
    lifecycle,
    created_at: '2026-10-01T00:00:00Z',
    updated_at: '2026-10-01T00:00:00Z',
  } satisfies NodeProvisionResource
}

function show(ui: ReactNode, provisions?: NodeProvisionResource[]) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, staleTime: Infinity } },
  })
  if (provisions) client.setQueryData(nodeProvisionKeys.list(), provisions)
  return render(
    <QueryClientProvider client={client}>
      <NodesI18n>{ui}</NodesI18n>
    </QueryClientProvider>,
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('server lifecycle', () => {
  it.each<[ServerLifecycleState, string]>([
    ['creating', 'Creating'],
    ['enrolling', 'Enrolling'],
    ['ready', 'Ready'],
    ['draining', 'Draining'],
    ['drained', 'Drained'],
    ['deleting', 'Deleting'],
    ['delete_failed', 'Delete failed'],
  ])('shows %s in words', (state, label) => {
    show(
      <NodeLifecycleChip node={{ schedulable: true, lifecycle: { state } }} />,
    )
    expect(screen.getByText(label)).toBeInTheDocument()
  })

  it('falls back to cordoned when the server sends no lifecycle', () => {
    show(<NodeLifecycleChip node={{ schedulable: false }} />)
    expect(screen.getByText('Cordoned')).toBeInTheDocument()
  })

  it('says what the provider answered while a delete runs, without a retry', () => {
    show(
      <NodeDeleteNotice
        node={{
          name: 'web-1',
          lifecycle: {
            state: 'deleting',
            since: '2026-10-01T00:00:00Z',
            provider_answer: 'accepted, not gone yet',
            provision_id: 'npv_1',
          },
        }}
      />,
    )
    expect(
      screen.getByText('Last answer: accepted, not gone yet'),
    ).toBeInTheDocument()
    expect(screen.getByText(/^Since /)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Try again' })).toBeNull()
  })

  it('lists servers without a node and retries a failed delete without force', async () => {
    const fetchMock = vi.fn<typeof fetch>((_url, init) => {
      // The delete answers one server, the refetch after it a list.
      const body =
        init?.method === 'DELETE'
          ? server('lost', { state: 'deleting' })
          : [server('lost', { state: 'deleting' })]
      return Promise.resolve(
        new Response(JSON.stringify(body), { status: 202 }),
      )
    })
    vi.stubGlobal('fetch', fetchMock)
    show(<UnsettledServersCard />, [
      server('lost', { state: 'delete_failed', reason: 'status 401' }),
      server('new', { state: 'creating' }),
      server('fine', { state: 'ready' }),
    ])
    expect(screen.getByText('Reason: status 401')).toBeInTheDocument()
    expect(screen.getByText('new')).toBeInTheDocument()
    expect(screen.queryByText('fine')).toBeNull()

    fireEvent.click(screen.getByRole('button', { name: 'Try again' }))
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        '/api/v1/node-provisions/npv_lost',
        { method: 'DELETE' },
      )
    })
  })

  it('says the list failed to load and retries', async () => {
    const fetchMock = vi.fn<typeof fetch>((url) =>
      Promise.resolve(
        url === '/api/v1/node-provisions'
          ? new Response(JSON.stringify({ error: 'boom' }), { status: 500 })
          : new Response('[]', { status: 200 }),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    show(<UnsettledServersCard />)
    expect(
      await screen.findByText(/^Could not load cloud servers/),
    ).toBeInTheDocument()
    const calls = () =>
      fetchMock.mock.calls.filter(([url]) => url === '/api/v1/node-provisions')
        .length
    const before = calls()
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))
    await waitFor(() => {
      expect(calls()).toBeGreaterThan(before)
    })
  })

  it('stays empty when no server is on its way in or out', () => {
    const { container } = show(<UnsettledServersCard />, [
      server('fine', { state: 'ready' }),
    ])
    expect(container).toBeEmptyDOMElement()
  })
})

describe('undo a drain', () => {
  const node = (state: ServerLifecycleState) =>
    ({
      id: 'n1',
      name: 'web-1',
      status: 'online',
      schedulable: false,
      lifecycle: { state },
    }) as NodeResource

  it('says that moved apps stay where they are', () => {
    show(<CordonNodeDialog node={node('drained')} />)
    fireEvent.click(screen.getByRole('button', { name: 'Undo drain' }))
    expect(
      screen.getByText(/do not move back by themselves/),
    ).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Uncordon node' })).toBeEnabled()
  })

  it('is refused while the server is being deleted', () => {
    show(<CordonNodeDialog node={node('deleting')} />)
    fireEvent.click(screen.getByRole('button', { name: 'Uncordon' }))
    expect(
      screen.getByText(/cannot be put back in service/),
    ).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Uncordon node' })).toBeDisabled()
  })
})

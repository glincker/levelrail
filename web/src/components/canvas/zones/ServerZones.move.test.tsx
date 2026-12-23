import { fireEvent, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '../../../test/renderWithQuery'
import { ServerZones } from './ServerZones'

const navigate = vi.fn()
let search: { arriving?: string } = {}

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: React.ReactNode }) => <a>{children}</a>,
  useLocation: () => '/projects/p-1?view=canvas',
  useNavigate: () => navigate,
  useSearch: () => search,
}))

const node = (id: string, name: string, local: boolean) => ({
  id,
  name,
  is_local: local,
  status: 'online',
  schedulable: true,
})

const preview = {
  kind: 'database',
  resource: 'orders',
  stateful: true,
  volumes: [],
  method: 'volume_copy',
  image_transfer: 'image_pull',
  downtime: true,
  data_size_bytes: 1048576,
  allowed: true,
}

const move = {
  id: 'm1',
  kind: 'database',
  resource: 'orders',
  status: 'rolled_back',
  phase: 'done',
  error: 'target ran out of disk',
  steps: [],
}

function respond(url: string, previewBody: object, servers: number): unknown {
  if (url.includes('/move/preview')) return previewBody
  if (url.endsWith('/move') || url.includes('/node-moves/m1')) return move
  if (url.includes('/node-moves?')) return []
  if (url.endsWith('/api/v1/nodes'))
    return [node('a', 'alpha', true), node('b', 'beta', false)].slice(
      0,
      servers,
    )
  if (url.includes('/databases'))
    return [{ name: 'orders', engine: 'postgres', node_id: 'a' }]
  return url.includes('/apps')
    ? []
    : { nodes: [], pairs: [], resources: [], risks: [] }
}

function stubFetch(previewBody: object, servers = 2) {
  const calls: string[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      calls.push(`${init?.method ?? 'GET'} ${url}`)
      return Promise.resolve(
        new Response(JSON.stringify(respond(url, previewBody, servers))),
      )
    }),
  )
  return calls
}

function render() {
  renderWithQueryI18n(
    <ServerZones
      canMove
      nodes={[
        {
          id: 'database:orders',
          kind: 'database',
          label: 'orders',
          status: { variant: 'success', label: 'Running' },
        } as never,
      ]}
    />,
  )
}

const open = async () =>
  fireEvent.click(
    await screen.findByRole('button', {
      name: 'Move orders to another server',
    }),
  )

afterEach(() => {
  vi.unstubAllGlobals()
  search = {}
})

describe('moving between servers', () => {
  it('explains the dry run, moves on confirm and reports a rollback', async () => {
    const calls = stubFetch(preview)
    render()
    await open()
    expect(
      await screen.findByText('It will be offline while its data moves.'),
    ).toBeTruthy()
    expect(calls.some((c) => c.startsWith('POST'))).toBe(false)
    fireEvent.click(screen.getByRole('button', { name: 'Move' }))
    expect(await screen.findByText('target ran out of disk')).toBeTruthy()
    expect(screen.getByText('Move rolled back')).toBeTruthy()
  })

  it('cannot confirm a refused move and says why', async () => {
    stubFetch({ ...preview, allowed: false, refusal: 'beta is cordoned' })
    render()
    await open()
    expect(await screen.findByText('beta is cordoned')).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Move' })).toHaveProperty(
      'disabled',
      true,
    )
  })

  it('offers no move or drag with a single server', async () => {
    stubFetch(preview, 1)
    render()
    const row = (await screen.findByText('orders')).closest('li')
    expect(row?.getAttribute('draggable')).toBe('false')
    expect(
      screen.queryByRole('button', { name: 'Move orders to another server' }),
    ).toBeNull()
    expect(screen.getByText('Add a server')).toBeTruthy()
  })

  it('highlights an arriving server and clears the param', async () => {
    search = { arriving: 'beta' }
    stubFetch(preview)
    render()
    expect(await screen.findByText('Just added')).toBeTruthy()
    expect(navigate).toHaveBeenCalled()
  })

  it('marks which servers accept a dragged card', async () => {
    stubFetch(preview)
    render()
    const row = (await screen.findByText('orders')).closest('li')
    fireEvent.dragStart(row as HTMLElement, {
      dataTransfer: { setData: vi.fn() },
    })
    await waitFor(() => expect(screen.getByText('Can move here')).toBeTruthy())
  })
})

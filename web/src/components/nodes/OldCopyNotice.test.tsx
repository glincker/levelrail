import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { OldCopyNotice } from './OldCopyNotice'
import type { NodeMove } from '../../types/nodeMoves'
import type { SystemVolume } from '../../queries/systemVolumes'
import '@/test/allI18n'

vi.mock('../../hooks/useIsRoot', () => ({ useIsRoot: () => true }))

const move: NodeMove = {
  id: 'm1',
  kind: 'app',
  resource: 'web',
  from_node_id: '',
  to_node_id: 'node-b',
  stateful: true,
  volumes: ['web-data'],
  phase: 'done',
  status: 'succeeded',
  steps: [],
  started_at: '2026-01-01T00:00:00Z',
  updated_at: '2026-01-01T00:00:00Z',
}

const volume: SystemVolume = { name: 'web-data', owner: 'web', mounted: false }

function setup(over: Partial<NodeMove> = {}, vol: SystemVolume = volume) {
  const fetchMock = vi.fn((url: string, init?: RequestInit) => {
    if (init?.method === 'DELETE') {
      return Promise.resolve(new Response(null, { status: 204 }))
    }
    if (url.endsWith('/placement')) {
      return Promise.resolve(Response.json({ node_id: 'node-b' }))
    }
    return Promise.resolve(
      Response.json(url.endsWith('/system/volumes') ? [vol] : []),
    )
  })
  vi.stubGlobal('fetch', fetchMock)
  const { container } = render(
    <QueryClientProvider client={new QueryClient()}>
      <OldCopyNotice move={{ ...move, ...over }} />
    </QueryClientProvider>,
  )
  return { fetchMock, container }
}

afterEach(() => vi.unstubAllGlobals())

describe('OldCopyNotice', () => {
  it('says what is lost and removes only after the volume name is typed', async () => {
    const { fetchMock } = setup()
    await userEvent.click(
      await screen.findByRole('button', { name: 'Remove old copy' }),
    )
    expect(screen.getByText(/cannot be undone/)).toBeInTheDocument()
    const confirm = screen.getByRole('button', { name: 'Remove old copy' })
    expect(confirm).toBeDisabled()
    await userEvent.type(screen.getByRole('textbox'), 'web-data')
    await userEvent.click(confirm)
    await waitFor(() =>
      expect(fetchMock).toHaveBeenCalledWith(
        '/api/v1/system/volumes/web-data?force=true&confirm=web-data&move_id=m1',
        { method: 'DELETE' },
      ),
    )
  })

  it('is refused while the volume is mounted', async () => {
    setup({}, { ...volume, mounted: true })
    expect(
      await screen.findByRole('button', { name: 'Remove old copy' }),
    ).toBeDisabled()
  })

  it.each([
    ['a running move', { status: 'running' as const }],
    ['a remote source', { from_node_id: 'node-c' }],
  ])('shows nothing for %s', async (_name, over) => {
    const { container } = setup(over)
    await new Promise((r) => setTimeout(r, 20))
    expect(container).toBeEmptyDOMElement()
  })
})

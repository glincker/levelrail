import { fireEvent, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '../../../test/renderWithQuery'
import { MoveHistory } from './MoveHistory'
import { MoveProgress } from './MoveProgress'

const move = (over: object) => ({
  id: 'm1',
  kind: 'database',
  resource: 'orders',
  from_node_id: 'a',
  to_node_id: 'b',
  status: 'running',
  phase: 'copy_volumes',
  steps: [],
  started_at: '2026-01-02T03:04:05Z',
  ...over,
})

function stubFetch(body: object) {
  const calls: string[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      calls.push(`${init?.method ?? 'GET'} ${url}`)
      return Promise.resolve(new Response(JSON.stringify(body)))
    }),
  )
  return calls
}

const render = () =>
  renderWithQueryI18n(
    <MoveProgress moveId="m1" name="orders" onDismiss={vi.fn()} />,
  )

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('following a move', () => {
  it('cancels a running move through the cancel route', async () => {
    const calls = stubFetch(move({}))
    render()
    fireEvent.click(
      await screen.findByRole('button', { name: 'Cancel the move of orders' }),
    )
    await waitFor(() =>
      expect(calls).toContain('POST /api/v1/node-moves/m1/cancel'),
    )
  })

  it('offers no cancel once the new copy is being placed', async () => {
    stubFetch(move({ phase: 'place' }))
    render()
    expect(await screen.findByText('Moving')).toBeTruthy()
    expect(screen.queryByRole('button')).toBeNull()
  })

  it.each([
    [
      { status: 'rolled_back', cancel_requested: true, error: 'canceled' },
      'Move cancelled',
    ],
    [{ status: 'rolled_back', error: 'disk full' }, 'Move rolled back'],
    [{ status: 'succeeded' }, 'Move complete'],
  ])('names how it ended: %o', async (over, label) => {
    stubFetch(move({ phase: 'done', ...over }))
    render()
    expect(await screen.findByText(label)).toBeTruthy()
  })

  it('offers retry and start on the old server after a failure', async () => {
    const calls = stubFetch(move({ status: 'rolled_back', phase: 'done' }))
    render()
    fireEvent.click(await screen.findByRole('button', { name: 'Retry move' }))
    await waitFor(() =>
      expect(calls).toContain('POST /api/v1/databases/orders/move'),
    )
    expect(
      screen.getByRole('button', { name: 'Start on the old server' }),
    ).toBeTruthy()
  })

  it('shows copy progress and each step once', async () => {
    const step = (outcome: string) => ({
      phase: 'stop_source',
      outcome,
      at: outcome,
    })
    stubFetch(
      move({
        steps: [step('waiting'), step('ok')],
        progress: { bytes_copied: 1024, total_bytes: 4096 },
      }),
    )
    render()
    expect(await screen.findByText('1.0 KiB of 4.0 KiB copied')).toBeTruthy()
    expect(screen.getAllByText('Stopping on the source node')).toHaveLength(1)
  })

  it('lists past moves with their route', async () => {
    stubFetch([move({ status: 'succeeded', phase: 'done' })])
    renderWithQueryI18n(<MoveHistory servers={[]} onClose={vi.fn()} />)
    expect(await screen.findByText(/a to b/)).toBeTruthy()
    expect(screen.getByText('Move complete')).toBeTruthy()
  })
})

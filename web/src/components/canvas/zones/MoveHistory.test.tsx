import { fireEvent, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '../../../test/renderWithQuery'
import type { NodeResource } from '../../../types/nodeDetail'
import { MoveHistory } from './MoveHistory'
import type { ZoneServer } from './zoneModel'

function server(id: string, workloads: ZoneServer['workloads']): ZoneServer {
  return {
    id,
    name: `server-${id}`,
    isLocal: false,
    node: { id, name: `server-${id}` } as NodeResource,
    workloads,
    otherCount: 0,
  }
}

const failed = {
  id: 'm1',
  kind: 'app',
  resource: 'web',
  from_node_id: 'a',
  to_node_id: 'b',
  status: 'failed',
  phase: 'verify',
  steps: [],
  started_at: '2026-01-02T03:04:05Z',
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('MoveHistory', () => {
  it('reopens a failed move with the same target', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(
          new Response(
            JSON.stringify(
              url.includes('/move/preview')
                ? { allowed: true, downtime: false, volumes: [] }
                : [failed],
            ),
          ),
        ),
      ),
    )
    renderWithQueryI18n(
      <MoveHistory
        servers={[
          server('a', [{ kind: 'app', name: 'web', nodeId: 'a' }]),
          server('c', []),
          server('b', []),
        ]}
        onClose={vi.fn()}
      />,
    )
    fireEvent.click(
      await screen.findByRole('button', { name: 'Retry the move of web' }),
    )
    const select = await screen.findByLabelText('Move to')
    expect((select as HTMLSelectElement).value).toBe('b')
  })
})

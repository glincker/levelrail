import { fireEvent, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '../../../test/renderWithQuery'
import AreaWhatIfDialog from './AreaWhatIfDialog'
import { exactZone } from './areaFailure'
import type { ZoneServer } from './zoneModel'

const server = (id: string, zone?: string) =>
  ({ id, name: id, isLocal: false, node: { zone } }) as ZoneServer

const placed: Record<string, object[]> = {
  a: [
    { name: 'web', from_node_id: 'a', node_id: 'c', node_name: 'c' },
    { name: 'api', from_node_id: 'a', node_id: 'b', node_name: 'b' },
  ],
  b: [{ name: 'orders', from_node_id: 'b', unplaced: 'volume is here' }],
}

function stubFetch() {
  const calls: string[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string) => {
      calls.push(url)
      const node = new URL(url, 'http://x').searchParams.get('node') ?? ''
      return Promise.resolve(
        new Response(JSON.stringify({ placed: placed[node] ?? [] })),
      )
    }),
  )
  return calls
}

afterEach(() => vi.unstubAllGlobals())

describe('cloud or region what-if', () => {
  it('uses a zone only when it covers exactly the area', () => {
    const [a, b, c] = [server('a', 'z1'), server('b', 'z1'), server('c', 'z2')]
    expect(exactZone([a, b], [a, b, c])).toBe('z1')
    expect(exactZone([a], [a, b, c])).toBeNull()
    expect(exactZone([a, c], [a, b, c])).toBeNull()
  })

  it('lists what stays down first, including targets that are lost too', async () => {
    stubFetch()
    const lost = [server('a'), server('b')]
    const onClose = vi.fn()
    renderWithQueryI18n(
      <AreaWhatIfDialog
        area={{ name: 'fsn1', servers: lost }}
        servers={[...lost, server('c')]}
        onClose={onClose}
      />,
    )
    expect(
      await screen.findByText('Stays down: 2. Would move: 1.'),
    ).toBeTruthy()
    const rows = screen.getAllByRole('listitem').map((li) => li.textContent)
    expect(rows[0]).toContain('orders')
    expect(rows[1]).toContain('api')
    expect(rows[2]).toContain('web')
    fireEvent.click(screen.getAllByRole('button', { name: 'Close' })[0]!)
    expect(onClose).toHaveBeenCalled()
  })

  it('asks once for an exact zone', async () => {
    const calls = stubFetch()
    const lost = [server('a', 'z1'), server('b', 'z1')]
    renderWithQueryI18n(
      <AreaWhatIfDialog
        area={{ name: 'fsn1', servers: lost }}
        servers={lost}
        onClose={() => {}}
      />,
    )
    expect(
      await screen.findByText('Nothing runs on these servers.'),
    ).toBeTruthy()
    expect(calls).toEqual(['/api/v1/nodes/failure-simulation?zone=z1'])
  })
})

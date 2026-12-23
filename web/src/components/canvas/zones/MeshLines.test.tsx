import { screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { renderWithQueryI18n } from '../../../test/renderWithQuery'
import type { MeshConnectivity, MeshPairStatus } from '../../../types/nodeMoves'
import { linkPath } from './meshGeometry'
import { MeshLines } from './MeshLines'

const link = { state: 'healthy' as const }
const pair = (a: string, b: string, status: MeshPairStatus) => ({
  a,
  b,
  status,
  a_to_b: link,
  b_to_a: link,
})

const mesh: MeshConnectivity = {
  nodes: ['one', 'two', 'three'].map((id) => ({
    id,
    name: id,
    mesh_address: '',
  })),
  pairs: [
    pair('one', 'two', 'ok'),
    pair('one', 'three', 'down'),
    pair('two', 'three', 'down'),
  ],
  checked_at: '',
}

describe('MeshLines', () => {
  it('draws a named line per pair, red and pulsing only with motion when down', async () => {
    const { container } = renderWithQueryI18n(
      <div>
        <MeshLines mesh={mesh} />
        {mesh.nodes.map((n) => (
          <article key={n.id} data-server-id={n.id} />
        ))}
      </div>,
    )
    const down = await screen.findByRole('img', { name: 'one to three: down' })
    expect(container.querySelectorAll('path')).toHaveLength(3)
    const cls = down.querySelector('path')?.getAttribute('class')
    expect(cls).toContain('stroke-tone-danger-solid')
    expect(cls).toContain('motion-safe:animate-pulse')
    expect(container.querySelector('svg')?.getAttribute('class')).toContain(
      'max-sm:hidden',
    )
  })

  it('routes a line under cards that share a row', () => {
    const box = { y: 0, w: 100, h: 100 }
    expect(linkPath({ x: 200, ...box }, { x: 0, ...box })).toBe(
      'M70,100 C70,133.6 230,133.6 230,100',
    )
  })
})

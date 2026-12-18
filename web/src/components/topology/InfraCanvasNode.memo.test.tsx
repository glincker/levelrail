import { describe, expect, it, vi } from 'vitest'
import { useState } from 'react'
import { act, fireEvent } from '@testing-library/react'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { useStableCallback } from '../../hooks/useStableCallback'
import { InfraCanvasNode } from './InfraCanvasNode'
import type { ProjectTopologyNode } from '../../types/projectTopology'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children, to }: { children: React.ReactNode; to: string }) => (
    <a href={to}>{children}</a>
  ),
}))

const glyph = vi.hoisted(() => vi.fn())
vi.mock('./InfraCanvasGlyph', () => ({
  NodeGlyph: (p: { kind: string }) => {
    glyph(p.kind)
    return null
  },
}))

const node = { id: 'app:web', kind: 'app', label: 'web' } as ProjectTopologyNode
const other = {
  id: 'db:api',
  kind: 'database',
  label: 'api',
} as ProjectTopologyNode

const STILL_AT = { x: 400, y: 0 }

// Mimics the canvas: a parent that re-renders on every move with stable handlers.
function Host() {
  const [pos, setPos] = useState({ x: 0, y: 0 })
  const move = useStableCallback((_id: string, to: { x: number; y: number }) =>
    setPos(to),
  )
  const select = useStableCallback(() => undefined)
  const end = useStableCallback(() => undefined)
  return (
    <>
      <>
        <InfraCanvasNode
          node={node}
          position={pos}
          health="healthy"
          scale={1}
          selected={false}
          onSelect={select}
          onMove={move}
          onMoveEnd={end}
        />
      </>
      <>
        <InfraCanvasNode
          node={other}
          position={STILL_AT}
          health="healthy"
          scale={1}
          selected={false}
          onSelect={select}
          onMove={move}
          onMoveEnd={end}
        />
      </>
    </>
  )
}

describe('InfraCanvasNode memo', () => {
  it('does not re-render an untouched card while another one drags', () => {
    const { getByRole } = renderWithQueryI18n(<Host />)
    const mover = getByRole('button', { name: /web/ })
    mover.setPointerCapture = vi.fn()
    mover.hasPointerCapture = () => false
    fireEvent.pointerDown(mover, { button: 0, clientX: 0, clientY: 0 })
    const stillDraws = () =>
      glyph.mock.calls.filter(([k]) => k === 'database').length
    const settled = stillDraws()
    for (let i = 1; i <= 10; i++)
      act(() => {
        fireEvent.pointerMove(mover, { clientX: i * 10, clientY: 0 })
      })
    expect(stillDraws()).toBe(settled)
    expect(mover.parentElement?.getAttribute('style')).toContain('100px')
  })
})

import { describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { InfraCanvasNode } from './InfraCanvasNode'
import type { ProjectTopologyNode } from '../../types/projectTopology'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children, to }: { children: React.ReactNode; to: string }) => (
    <a href={to}>{children}</a>
  ),
}))

const node = {
  id: 'app:web',
  kind: 'app',
  label: 'web',
  status: { label: 'Failed', variant: 'destructive' },
} as unknown as ProjectTopologyNode

function draw(quietAlert: boolean) {
  renderWithQueryI18n(
    <InfraCanvasNode
      node={node}
      position={{ x: 0, y: 0 }}
      health="failed"
      scale={1}
      selected={false}
      quietAlert={quietAlert}
      onSelect={vi.fn()}
      onMove={vi.fn()}
      onMoveEnd={vi.fn()}
    />,
  )
  return screen.getByRole('button', { name: /web/ })
}

describe('InfraCanvasNode failed outline', () => {
  it('keeps the strong outline when few cards fail', () => {
    expect(draw(false).className).toContain('ring-destructive/40')
  })
  it('drops the ring and softens the border when most cards fail', () => {
    const cls = draw(true).className
    expect(cls).toContain('border-destructive/40')
    expect(cls).not.toContain('ring-destructive/40')
  })
})

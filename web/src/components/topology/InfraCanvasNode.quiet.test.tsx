import { describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { InfraCanvasNode } from './InfraCanvasNode'
import { InfraCanvasBadges } from './InfraCanvasBadges'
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

describe('InfraCanvasBadges copy', () => {
  it('copies the https URL of a domain', () => {
    const writeText = vi.fn().mockResolvedValue(undefined)
    Object.defineProperty(navigator, 'clipboard', {
      value: { writeText },
      configurable: true,
    })
    renderWithQueryI18n(
      <InfraCanvasBadges
        domains={[
          {
            id: 'domain:a',
            kind: 'domain',
            label: 'cachy.dev',
          } as unknown as ProjectTopologyNode,
        ]}
        mode="names"
        activeId={null}
        onOpen={vi.fn()}
      />,
    )
    screen.getByRole('button', { name: 'Copy URL for cachy.dev' }).click()
    expect(writeText).toHaveBeenCalledWith('https://cachy.dev')
  })

  it('renders no copy button at compact zoom and blocks default on pointerdown', () => {
    const domains = [
      {
        id: 'domain:a',
        kind: 'domain',
        label: 'cachy.dev',
      } as unknown as ProjectTopologyNode,
    ]
    const { unmount } = renderWithQueryI18n(
      <InfraCanvasBadges
        domains={domains}
        mode="icons"
        activeId={null}
        onOpen={vi.fn()}
      />,
    )
    expect(
      screen.queryByRole('button', { name: 'Copy URL for cachy.dev' }),
    ).toBeNull()
    unmount()
    renderWithQueryI18n(
      <InfraCanvasBadges
        domains={domains}
        mode="names"
        activeId={null}
        onOpen={vi.fn()}
      />,
    )
    const btn = screen.getByRole('button', { name: 'Copy URL for cachy.dev' })
    const ev = new Event('pointerdown', { bubbles: true, cancelable: true })
    btn.dispatchEvent(ev)
    expect(ev.defaultPrevented).toBe(true)
  })
})

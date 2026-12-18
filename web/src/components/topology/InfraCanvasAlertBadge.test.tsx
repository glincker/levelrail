import { describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { InfraCanvasAlertBadge } from './InfraCanvasAlertBadge'
import type { ProjectTopologyNode } from '../../types/projectTopology'

vi.mock('@tanstack/react-router', () => ({
  Link: ({
    children,
    to,
    search,
    className,
    'aria-label': label,
  }: {
    children: React.ReactNode
    to: string
    search?: { app: string }
    className?: string
    'aria-label': string
  }) => (
    <a
      href={search ? `${to}?app=${search.app}` : to}
      aria-label={label}
      className={className}
    >
      {children}
    </a>
  ),
}))

const counts = vi.hoisted(() => ({ map: new Map<string, number>() }))
vi.mock('../../hooks/useFiringAlertCounts', () => ({
  useFiringAlertCounts: () => counts.map,
}))

const app = { id: 'app:web', kind: 'app', label: 'web' } as ProjectTopologyNode

describe('InfraCanvasAlertBadge', () => {
  it('renders nothing without firing alerts', () => {
    counts.map = new Map()
    const { container } = renderWithQueryI18n(
      <InfraCanvasAlertBadge node={app} lod="full" />,
    )
    expect(container.firstChild).toBeNull()
  })

  it('shows a count link to the inbox filtered to the app', () => {
    counts.map = new Map([['web', 3]])
    const { getByRole } = renderWithQueryI18n(
      <InfraCanvasAlertBadge node={app} lod="full" />,
    )
    const link = getByRole('link')
    expect(link.textContent).toBe('3')
    expect(link.getAttribute('href')).toBe('/inbox?app=web')
    expect(link.getAttribute('aria-label')).toContain('3')
  })

  it('matches database alerts on the kind prefixed key', () => {
    counts.map = new Map([['database:pg-main', 2]])
    const db = {
      id: 'database:pg-main',
      kind: 'database',
      label: 'pg-main',
    } as ProjectTopologyNode
    const { container } = renderWithQueryI18n(
      <InfraCanvasAlertBadge node={db} lod="full" />,
    )
    expect(container.textContent).toContain('2')
    expect(container.querySelector('a')?.getAttribute('href')).toBe(
      '/inbox?app=database:pg-main',
    )
  })

  it('keeps a 10px minimum linked dot when compact', () => {
    counts.map = new Map([['web', 1]])
    const { getByRole } = renderWithQueryI18n(
      <InfraCanvasAlertBadge node={app} lod="compact" />,
    )
    const link = getByRole('link')
    expect(link.getAttribute('aria-label')).toContain('web')
    expect(link.getAttribute('href')).toBe('/inbox?app=web')
    // 10px divided by the zoom keeps the dot at 10 screen px (30px at zoom 0.33).
    expect(link.className).toContain('size-[calc(10px/var(--canvas-scale,1))]')
  })
})

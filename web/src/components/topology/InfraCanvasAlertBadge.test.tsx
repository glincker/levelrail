import { describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { InfraCanvasAlertBadge } from './InfraCanvasAlertBadge'
import type { ProjectTopologyNode } from '../../types/projectTopology'

vi.mock('@tanstack/react-router', () => ({
  Link: ({
    children,
    to,
    'aria-label': label,
  }: {
    children: React.ReactNode
    to: string
    'aria-label': string
  }) => (
    <a href={to} aria-label={label}>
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

  it('shows a count link to the app alerts tab', () => {
    counts.map = new Map([['web', 3]])
    const { getByRole } = renderWithQueryI18n(
      <InfraCanvasAlertBadge node={app} lod="full" />,
    )
    const link = getByRole('link')
    expect(link.textContent).toBe('3')
    expect(link.getAttribute('href')).toBe('/apps/$name/alerts')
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
  })

  it('collapses to a dot with screen reader text when compact', () => {
    counts.map = new Map([['web', 1]])
    const { queryByRole, container } = renderWithQueryI18n(
      <InfraCanvasAlertBadge node={app} lod="compact" />,
    )
    expect(queryByRole('link')).toBeNull()
    expect(container.querySelector('.sr-only')?.textContent).toContain('1')
    expect(container.firstElementChild?.className).toContain('--canvas-scale')
  })
})

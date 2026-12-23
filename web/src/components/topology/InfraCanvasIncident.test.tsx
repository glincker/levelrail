import { screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import InfraCanvasIncident from './InfraCanvasIncident'

vi.mock('@tanstack/react-router', () => ({
  Link: ({
    children,
    to,
    search,
    'aria-label': label,
  }: {
    children: React.ReactNode
    to: string
    search: { id: string }
    'aria-label': string
  }) => (
    <a href={`${to}?id=${search.id}`} aria-label={label}>
      {children}
    </a>
  ),
}))

const incident = (id: string, app: string, state: string) => ({
  id,
  title: id,
  source: 'alert',
  source_ref: `rule:r1|${app}`,
  internal_state: state,
  starts_at: '2026-01-01T00:00:00Z',
})

afterEach(() => vi.unstubAllGlobals())

describe('InfraCanvasIncident', () => {
  it('marks the app with an open incident, not the resolved one', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(
            JSON.stringify([
              incident('inc-open', 'web', 'acknowledged'),
              incident('inc-done', 'api', 'resolved'),
            ]),
          ),
        ),
      ),
    )
    renderWithQueryI18n(
      <>
        <InfraCanvasIncident kind="app" name="web" variant="full" />
        <InfraCanvasIncident kind="app" name="api" variant="full" />
      </>,
    )
    const link = await screen.findByRole('link')
    expect(link.getAttribute('href')).toBe('/incidents?id=inc-open')
    expect(link.getAttribute('aria-label')).toContain('web')
    expect(screen.getAllByRole('link')).toHaveLength(1)
  })
})

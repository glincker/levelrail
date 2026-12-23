import { fireEvent, screen } from '@testing-library/react'
import { useState } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { FleetMap } from './FleetMap'

vi.mock('@tanstack/react-router', () => ({
  Link: ({
    children,
    'aria-label': label,
  }: {
    children: React.ReactNode
    'aria-label'?: string
  }) => (
    <a href="/" aria-label={label}>
      {children}
    </a>
  ),
  useRouter: () => null,
}))

const node = (id: string, local: boolean) => ({
  id,
  name: id,
  is_local: local,
  status: 'online',
  schedulable: true,
  provider: local ? 'hetzner' : 'digitalocean',
})

const row = (name: string, project: string, nodeId: string) => ({
  name,
  image: 'nginx',
  engine: 'postgres',
  project_id: project,
  node_id: nodeId,
  status: { label: 'Running', variant: 'success' },
})

function respond(url: string): unknown {
  if (url.endsWith('/api/v1/nodes'))
    return [node('alpha', true), node('beta', false), node('gamma', false)]
  if (url.includes('/projects'))
    return [
      { id: 'p1', name: 'shop' },
      { id: 'p2', name: 'blog' },
    ]
  if (url.endsWith('/incidents'))
    return [
      {
        id: 'inc-1',
        title: 'web down',
        source: 'alert',
        source_ref: 'rule:r1|web',
        internal_state: 'triggered',
        starts_at: '2026-01-01T00:00:00Z',
      },
    ]
  if (url.includes('/databases')) return [row('orders', 'p1', 'alpha')]
  if (url.includes('/apps'))
    return [row('web', 'p1', 'beta'), row('posts', 'p2', 'gamma')]
  return {
    experimental: ['canvas'],
    nodes: [],
    pairs: [],
    resources: [],
    risks: [],
  }
}

function Harness() {
  const [project, setProject] = useState<string | null>(null)
  return <FleetMap project={project} onProjectChange={setProject} />
}

afterEach(() => vi.unstubAllGlobals())

describe('FleetMap', () => {
  it('shows each server and workload once and filters by project', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(new Response(JSON.stringify(respond(url)))),
      ),
    )
    renderWithQueryI18n(<Harness />)

    for (const name of ['alpha', 'beta', 'gamma'])
      expect(await screen.findAllByRole('article', { name })).toHaveLength(1)
    expect(
      await screen.findByRole('link', { name: /open incident on web/ }),
    ).toBeDefined()
    // The marked app is named twice: on its row and on the incident chip.
    for (const name of ['orders', 'web', 'posts'])
      expect(screen.getAllByText(name)).toHaveLength(name === 'web' ? 2 : 1)

    fireEvent.click(await screen.findByRole('button', { name: /^blog/ }))
    expect(screen.queryByText('orders')).toBeNull()
    expect(screen.getByText('posts')).toBeDefined()
    expect(screen.getAllByRole('article')).toHaveLength(3)
  })

  it('gives leaders a verdict, fixes and changes without addresses or images', async () => {
    const at = new Date().toISOString()
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) => {
        let body = respond(url)
        if (url.endsWith('/api/v1/nodes'))
          body = [node('10.0.0.7', false), node('alpha', true)]
        if (url.includes('/deployments'))
          body = { items: [{ app: 'web', status: 'failed', started_at: at }] }
        if (url.includes('/node-moves')) body = []
        if (url.includes('/usage/settings'))
          body = {
            settings: { currency: 'EUR' },
            nodes: [
              { priced: true, monthly_price: 24 },
              { priced: false, monthly_price: 0 },
            ],
          }
        if (url.includes('/backup'))
          body = {
            resources: [
              { kind: 'database', name: 'orders', state: 'unprotected' },
              {
                kind: 'volume',
                name: 'web-data-vol',
                app_name: 'web',
                state: 'failing',
              },
            ],
          }
        return Promise.resolve(new Response(JSON.stringify(body)))
      }),
    )
    const { container } = renderWithQueryI18n(
      <FleetMap project={null} onProjectChange={() => {}} view="leadership" />,
    )

    expect(await screen.findByText('Updating web failed')).toBeDefined()
    expect(screen.getByRole('status').textContent).toContain('attention')
    expect(screen.getByText('orders has no backups')).toBeDefined()
    expect(screen.getByText('Backups of web are failing')).toBeDefined()
    expect(await screen.findByText(/24\.00/)).toBeDefined()
    expect(screen.getByText('Add missing prices: 1')).toBeDefined()
    expect(container.textContent).not.toMatch(/10\.0\.0\.7|nginx|web-data-vol/)
  })
})

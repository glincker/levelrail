import { screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { ApiError } from '@/lib/apiError'
import { FleetMapWidget } from './FleetMapWidget'
import { renderWidget } from './testKit'

const state = vi.hoisted(() => ({ nodes: {} }))
vi.mock('@tanstack/react-router', async () =>
  (await import('./testKit')).routerMock(),
)
vi.mock('@tanstack/react-query', () => ({
  useQuery: () => ({ data: [], isPending: false }),
}))
vi.mock('@/queries/apps', () => ({ appKeys: { list: () => [] } }))
vi.mock('@/queries/databases', () => ({ databaseKeys: { list: () => [] } }))
vi.mock('@/queries/nodes', () => ({ useNodeListOptional: () => state.nodes }))
vi.mock('@/queries/fleetResourceUsage', () => ({
  useFleetResourceUsage: () => ({}),
}))
vi.mock('@/i18n/untypedNamespaceT', () => ({
  useUntypedNamespaceT: () => (key: string) => key,
}))

const node = (id: string, name: string, extra: object) => ({
  id,
  name,
  is_local: false,
  status: 'online',
  schedulable: true,
  ...extra,
})

describe('FleetMapWidget', () => {
  it('groups servers by cloud, flags offline ones and hides addresses', () => {
    state.nodes = {
      data: [
        node('a', 'web-1', { provider: 'hetzner', region: 'fsn1' }),
        node('b', '10.0.0.7', { status: 'offline' }),
      ],
    }
    renderWidget(<FleetMapWidget />)
    expect(screen.getByRole('region', { name: 'hetzner' })).toBeInTheDocument()
    expect(screen.getByText('Servers online: 1 of 2')).toBeInTheDocument()
    expect(screen.getByText('zones.health.offline')).toBeInTheDocument()
    expect(screen.queryByText('10.0.0.7')).not.toBeInTheDocument()
    expect(
      screen.getByRole('link', { name: 'Open fleet map' }),
    ).toHaveAttribute('href', '/map')
  })

  it('says so when the role cannot list servers', () => {
    state.nodes = { error: new ApiError(403, 'no') }
    renderWidget(<FleetMapWidget />)
    expect(
      screen.getByText('Your role cannot see servers.'),
    ).toBeInTheDocument()
  })
})

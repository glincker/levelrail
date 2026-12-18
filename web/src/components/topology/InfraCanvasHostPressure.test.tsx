import { describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { InfraCanvasHostPressure } from './InfraCanvasHostPressure'
import type { ProjectTopologyNode } from '../../types/projectTopology'

vi.mock('@tanstack/react-router', () => ({
  Link: ({
    children,
    to,
    ...rest
  }: {
    children: React.ReactNode
    to: string
    'aria-label'?: string
  }) => (
    <a href={to} aria-label={rest['aria-label']}>
      {children}
    </a>
  ),
}))

const capacity = vi.hoisted(() => {
  const state: { data?: object } = {}
  return state
})
vi.mock('../../queries/nodeCapacity', () => ({
  useNodeCapacity: () => capacity,
}))
vi.mock('../../queries/nodes', () => ({
  useNodeListOptional: () => ({
    data: [
      { id: 'n1', status: 'offline', last_seen_at: '2026-01-01T00:00:00Z' },
    ],
  }),
}))

const node = {
  id: 'node:n1',
  kind: 'node',
  label: 'vps1',
} as ProjectTopologyNode

function reading(level: string, percent: number) {
  return {
    status: {
      metrics: [
        { name: 'disk', level, percent, free: 1, total: 10 },
        { name: 'memory', level: 'ok', percent: 80, free: 1, total: 10 },
      ],
    },
  }
}

describe('InfraCanvasHostPressure', () => {
  it('shows used percent for a warned disk and a stale heartbeat only', () => {
    capacity.data = reading('warn', 9)
    renderWithQueryI18n(<InfraCanvasHostPressure node={node} />)
    expect(screen.getByText('Disk 91%')).toBeTruthy()
    expect(screen.queryByText(/Memory/)).toBeNull()
    expect(screen.getByText(/^Seen /)).toBeTruthy()
  })

  it('links each badge to alert setup', () => {
    capacity.data = reading('critical', 4)
    renderWithQueryI18n(<InfraCanvasHostPressure node={node} />)
    const link = screen.getByRole('link', { name: /Disk 96%, set up an alert/ })
    expect(link.getAttribute('href')).toBe('/alerts')
  })
})

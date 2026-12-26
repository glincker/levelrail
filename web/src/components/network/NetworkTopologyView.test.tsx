import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { NetworkTopologyView } from './NetworkTopologyView'
import { AllI18n } from '../../test/allI18n'
import type { NetworkTopologyResponse } from '../../types/networkTopology'

// Two groups and nothing placed: enough to get past the empty state.
const topology: NetworkTopologyResponse = {
  zone: 'internal',
  mesh_enabled: false,
  nodes: [],
  apps: [],
  databases: [],
  load_balancers: [],
  connections: [],
  groups: ['local', 'n1'].map((key) => ({
    key,
    kind: key === 'local' ? 'local' : 'node',
    name: key,
    schedulable: true,
    apps: [],
    databases: [],
  })),
}

describe('NetworkTopologyView legend', () => {
  it('is visible without opening anything', () => {
    const { container } = render(
      <AllI18n>
        <NetworkTopologyView topology={topology} />
      </AllI18n>,
    )

    expect(screen.getByText(/A server running Levelrail/)).toBeVisible()
    expect(screen.getByText(/With the mesh on/)).toBeVisible()
    expect(container.querySelector('details')).toBeNull()
  })
})

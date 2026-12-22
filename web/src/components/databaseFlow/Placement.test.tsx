import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { DatabasesI18n } from '../../test/databasesI18n'
import type { NodeProviderResource } from '../../types/nodeProvision'
import { PlacementCloud } from './PlacementCloud'
import { cloudChoices } from './cloudChoices'
import { ExistingNodes } from './Placement'
import type { PlacementNode } from './placementPick'

const providers = vi.hoisted(() => ({
  list: [] as { provider: string; connected?: boolean }[],
}))

vi.mock('../../queries/nodeProvision', () => ({
  useNodeProviders: () => ({ data: providers.list, isSuccess: true }),
  useNodeProviderRegions: () => ({ data: [] }),
  useNodeProviderSizes: () => ({ data: [] }),
}))
vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: React.ReactNode }) => (
    <a href="/x">{children}</a>
  ),
}))
vi.mock('../AddNodeWizard', () => ({
  AddNodeWizard: ({ triggerLabel }: { triggerLabel?: string }) => (
    <button type="button">{triggerLabel}</button>
  ),
}))

describe('placement calls to action', () => {
  afterEach(cleanup)

  it('offers to connect a cloud when none is connected', () => {
    providers.list = [{ provider: 'aws' }]
    render(
      <DatabasesI18n>
        <PlacementCloud />
      </DatabasesI18n>,
    )
    expect(screen.getByText('Connect a cloud account')).toBeInTheDocument()
    expect(screen.getByText(/costs money/i)).toBeInTheDocument()
  })

  it('marks providers the API does not know as coming soon', () => {
    const choices = cloudChoices([
      { provider: 'aws', connected: true },
    ] as NodeProviderResource[])
    expect(choices.find((c) => c.id === 'aws')?.connected).toBe(true)
    expect(choices.find((c) => c.id === 'azure')?.wired).toBe(false)
  })

  it('offers to add a node when only this server exists', async () => {
    render(
      <DatabasesI18n>
        <ExistingNodes
          others={[]}
          all={[]}
          nodeId=""
          onNode={() => undefined}
        />
      </DatabasesI18n>,
    )
    expect(await screen.findByText('Add a node')).toBeInTheDocument()
  })

  it('disables an unsuitable server with its reason', () => {
    const server: PlacementNode = {
      id: 'a',
      name: 'alpha',
      isLocal: false,
      online: true,
      schedulable: true,
      outdated: false,
      failing: false,
      workloads: 0,
      cpuArch: 'arm64',
      memoryFreeBytes: 4 * 1024 ** 3,
    }
    const small = { ...server, id: 'b', name: 'beta', memoryFreeBytes: 1024 }
    render(
      <DatabasesI18n>
        <ExistingNodes
          others={[server, small]}
          all={[server, small]}
          nodeId="a"
          onNode={() => undefined}
          needBytes={512 * 1024 ** 2}
          backup="none"
        />
      </DatabasesI18n>,
    )
    const ok = screen.getByRole('radio', { name: /^alpha/ })
    expect(ok).toBeEnabled()
    expect(ok).toHaveTextContent('arm64 CPU')
    expect(ok).toHaveTextContent('memory free')
    expect(ok).toHaveTextContent('No backup target')
    const bad = screen.getByRole('radio', { name: /^beta/ })
    expect(bad).toBeDisabled()
    expect(bad).toHaveTextContent('Not enough free memory for this size')
  })
})

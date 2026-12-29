import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import type { Deployment } from '../../types/deployment'
import { DeploymentDrawer } from './DeploymentDrawer'

vi.mock('react-i18next', async (load) => ({
  ...(await load<typeof import('react-i18next')>()),
  useTranslation: () => ({ t: (key: string) => key }),
}))
vi.mock('@tanstack/react-query', async (load) => ({
  ...(await load<typeof import('@tanstack/react-query')>()),
  useQuery: () => ({ data: undefined, isPending: false, isError: false }),
}))
vi.mock('@tanstack/react-router', async (load) => ({
  ...(await load<typeof import('@tanstack/react-router')>()),
  Link: () => null,
}))
vi.mock('../deployDetail/PortFix', () => ({
  PortFix: ({ port }: { port: number }) => <button>fix port {port}</button>,
}))
vi.mock('../apps/AgentContextButton', () => ({
  AgentContextButton: () => null,
}))
vi.mock('./DrawerActions', () => ({ DrawerActions: () => null }))
vi.mock('./DeployNoteEditor', () => ({ DeployNoteEditor: () => null }))
vi.mock('./ImageRefChip', () => ({ ImageRefChip: () => null }))
vi.mock('./DeploymentRow', () => ({
  EnvPill: () => null,
  StatusCell: () => null,
}))
vi.mock('../DeployPreviewThumb', () => ({ DeployPreviewThumb: () => null }))
vi.mock('../SupplyChainSection', () => ({ SupplyChainSection: () => null }))
vi.mock('../SecretScanSection', () => ({ SecretScanSection: () => null }))
vi.mock('../../lib/deploymentPresentation', async (load) => ({
  ...(await load<typeof import('../../lib/deploymentPresentation')>()),
  headline: () => 'deploy',
  subtitle: () => '',
  hasNote: () => false,
  isRollback: () => false,
  triggerLabel: () => 'manual',
  durationLabel: () => '',
}))

const failed = {
  id: 'dep_1',
  app: 'web',
  image: 'nginx',
  image_ref: '',
  status: 'failed',
  pr_number: null,
  error_summary: 'the app listens on port 8080 but the configured port is 3000',
} as unknown as Deployment

describe('DeploymentDrawer port fix', () => {
  it('offers the detected port on a failed deploy', () => {
    render(
      <DeploymentDrawer
        id="dep_1"
        deployment={failed}
        searching={false}
        now={0}
        onClose={vi.fn()}
        onAction={vi.fn()}
        onOpenDeployment={vi.fn()}
      />,
    )
    expect(screen.getByRole('button', { name: 'fix port 8080' })).toBeDefined()
  })
})

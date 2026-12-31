import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import type { Deployment } from '../../types/deployment'
import type { DiagnosisCause } from '../../types/diagnosis'
import { DeploymentDrawer } from './DeploymentDrawer'

const state = vi.hoisted(() => ({ causes: [] as DiagnosisCause[] }))

vi.mock('react-i18next', async (load) => ({
  ...(await load<typeof import('react-i18next')>()),
  useTranslation: () => ({ t: (key: string) => key }),
}))
vi.mock('@tanstack/react-query', async (load) => ({
  ...(await load<typeof import('@tanstack/react-query')>()),
  useQuery: () => ({ data: undefined, isPending: false, isError: false }),
}))
vi.mock('../../queries/diagnosis', () => ({
  useDiagnosis: () => ({ data: { causes: state.causes } }),
  useApplyDiagnosisFix: () => ({ mutate: vi.fn(), isPending: false }),
  useConnectDatabaseFix: () => ({ mutate: vi.fn(), isPending: false }),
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

function cause(code: string, field: string): DiagnosisCause {
  return {
    code,
    title: code,
    explanation: '',
    confidence: 'high',
    evidence: [],
    fixes: [
      {
        n: 1,
        label: 'change it',
        kind: 'patch',
        changes: [{ field, from: '1', to: '2' }],
      },
    ],
  }
}

function show(errorSummary: string) {
  const failed = {
    id: 'dep_1',
    app: 'web',
    image: 'nginx',
    image_ref: '',
    status: 'failed',
    pr_number: null,
    error_summary: errorSummary,
  } as unknown as Deployment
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
}

describe('DeploymentDrawer diagnosis', () => {
  it('offers the fix for a diagnosed out of memory failure', () => {
    state.causes = [cause('OOM_KILLED', 'resources.memory_bytes')]
    show('killed')
    expect(
      screen.getByRole('button', { name: /causeUi\.preview/ }),
    ).toBeDefined()
  })

  it('shows one button for a wrong port', () => {
    state.causes = [cause('WRONG_PORT', 'port')]
    show('the app listens on port 8080 but the configured port is 3000')
    expect(screen.getByRole('button', { name: 'fix port 8080' })).toBeDefined()
    expect(
      screen.queryByRole('button', { name: /causeUi\.preview/ }),
    ).toBeNull()
  })
})

import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import type { DeployState } from '../../lib/deployState'
import { RolloutTab } from './RolloutTab'
import type { TimelineRow } from './timelineRows'

vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (k: string) => k }),
}))
vi.mock('../ConditionsPanel', () => ({
  ConditionsPanel: () => <p>conditions-panel</p>,
}))
vi.mock('../DeployGatePanel', () => ({ DeployGatePanel: () => null }))
vi.mock('../ProbeAttemptsPanel', () => ({ ProbeAttemptsPanel: () => null }))
vi.mock('../deploySmoke/SmokeChecksCard', () => ({
  SmokeChecksCard: () => null,
}))
vi.mock('../errorTracking/DeployTrackingCard', () => ({
  DeployTrackingCard: () => null,
}))
vi.mock('./RolloutCountsPanel', () => ({ RolloutCountsPanel: () => null }))
vi.mock('./RolloutStateCard', () => ({ RolloutStateCard: () => null }))

const rows: TimelineRow[] = [
  {
    key: 'health-check',
    stage: { status: 'failed', detail: 'probe timed out' },
  } as unknown as TimelineRow,
]

describe('RolloutTab', () => {
  it('shows the failure reason and opens technical data from a button', async () => {
    render(
      <RolloutTab
        appName="web"
        deployId="d1"
        rows={rows}
        state={{ isStatic: false, stuck: false } as unknown as DeployState}
        nowMs={0}
        conditions={[]}
      />,
    )
    expect(screen.getByText('probe timed out').closest('details')).toBeNull()
    expect(screen.queryByText('conditions-panel')).toBeNull()
    await userEvent.click(
      screen.getByRole('button', { name: 'rollout.technical' }),
    )
    expect(screen.getByText('conditions-panel')).toBeTruthy()
  })
})

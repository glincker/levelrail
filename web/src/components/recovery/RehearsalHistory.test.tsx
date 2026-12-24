import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import type { RecoveryRehearsal } from '../../queries/controlPlaneDr'
import { AllI18n } from '../../test/allI18n'
import { RehearsalHistory } from './RehearsalHistory'

function run(
  id: string,
  state: RecoveryRehearsal['state'],
  seconds: number,
): RecoveryRehearsal {
  return {
    id,
    state,
    started_at: '2026-12-01T03:00:00Z',
    finished_at: '2026-12-01T03:01:00Z',
    steps: [],
    measured_rto_seconds: seconds,
    target_rto_seconds: 3600,
  }
}

describe('RehearsalHistory', () => {
  it('draws one bar per measured run and lists an interrupted one without a time', () => {
    const { container } = render(
      <AllI18n>
        <RehearsalHistory
          runs={[
            run('c', 'interrupted', 0),
            run('b', 'failed', 120),
            run('a', 'passed', 60),
          ]}
        />
      </AllI18n>,
    )
    expect(container.querySelectorAll('rect')).toHaveLength(2)
    expect(screen.getAllByRole('listitem')).toHaveLength(3)
    expect(screen.getByText('Interrupted')).toBeInTheDocument()
    expect(screen.queryByText('0s')).not.toBeInTheDocument()
  })

  it('needs two measured runs before it draws a chart', () => {
    render(
      <AllI18n>
        <RehearsalHistory runs={[run('a', 'passed', 60)]} />
      </AllI18n>,
    )
    expect(screen.queryByRole('img')).not.toBeInTheDocument()
  })
})

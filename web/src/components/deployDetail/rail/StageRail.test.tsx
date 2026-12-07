import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { DeployDetailI18n } from '@/test/deployDetailI18n'
import type { RailStage } from '../../../lib/deployRail'
import { StageRail } from './StageRail'
import { StepLines } from './StepLines'

const stages: RailStage[] = [
  { id: 'image', status: 'done', durationMs: 900, events: [] },
  { id: 'readiness', status: 'failed', durationMs: null, events: [] },
]

describe('StageRail', () => {
  it('names each status and moves with the arrow keys', () => {
    const onSelect = vi.fn()
    render(
      <DeployDetailI18n>
        <StageRail stages={stages} selected="image" onSelect={onSelect} />
      </DeployDetailI18n>,
    )
    const first = screen.getByRole('tab', { name: /image.*done/i })
    expect(first).toHaveAttribute('aria-selected', 'true')
    expect(screen.getByRole('tab', { name: /readiness.*failed/i })).toBeTruthy()
    fireEvent.keyDown(first, { key: 'ArrowDown' })
    expect(onSelect).toHaveBeenCalledWith('readiness')
    fireEvent.keyDown(first, { key: 'End' })
    expect(onSelect).toHaveBeenCalledWith('raw')
  })
})

describe('StepLines', () => {
  it('tucks digests and retries away unless the step failed', () => {
    render(
      <DeployDetailI18n>
        <StepLines
          showService={false}
          live={false}
          events={[
            {
              step: 'resolve_digest',
              status: 'done',
              timestamp: 't1',
              service: 'web',
              detail: 'digest sha256:abc',
              attempts: 3,
            },
            {
              step: 'readiness_gate',
              status: 'failed',
              timestamp: 't2',
              detail: 'no answer on port 80',
              attempts: 4,
            },
          ]}
        />
      </DeployDetailI18n>,
    )
    expect(screen.queryByText(/\(web\)/)).toBeNull()
    expect(screen.getByText('digest sha256:abc')).not.toBeVisible()
    expect(screen.getByText('no answer on port 80')).toBeVisible()
    expect(screen.getByText('tried 4 times')).toBeVisible()
    expect(screen.getByText('tried 3 times')).not.toBeVisible()
  })

  it('shows pull progress', () => {
    render(
      <DeployDetailI18n>
        <StepLines
          showService={false}
          live
          events={[
            {
              step: 'image_pull',
              status: 'running',
              timestamp: 't',
              detail: '42%, 3/7 layers',
            },
          ]}
        />
      </DeployDetailI18n>,
    )
    expect(screen.getByRole('progressbar')).toHaveAttribute('value', '42')
  })
})

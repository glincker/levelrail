import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { StepCard } from './StepCard'
import type { SetupGuideStep } from '../../lib/setupGuide'

const step: SetupGuideStep = {
  id: 'onboarding',
  title: 'Complete onboarding',
  state: 'todo',
  optional: true,
  estimate_minutes: 3,
  href: '/welcome?again=1',
}

vi.mock('@tanstack/react-router', () => ({
  Link: (props: { to: string; children?: React.ReactNode }) => (
    <a href={props.to}>{props.children}</a>
  ),
}))

describe('onboarding step', () => {
  it('lets any user skip it but not mark it done for everyone', () => {
    render(
      <ul>
        <StepCard
          step={step}
          canEdit={false}
          personal
          onSkip={vi.fn()}
          onUndo={vi.fn()}
          onMarkDone={vi.fn()}
        />
      </ul>,
    )
    expect(screen.getByRole('button', { name: /skip/i })).toBeTruthy()
    expect(screen.queryByRole('button', { name: /done/i })).toBeNull()
  })
})

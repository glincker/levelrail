import { fireEvent, render, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { OnboardingRun } from '../../lib/onboardingRun'
import { OnboardingFlowContext } from './onboardingContext'
import { flowValue } from './flowValue'
import { Wrap } from './onboardingTestKit'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children, to }: { children: React.ReactNode; to: string }) => (
    <a href={to}>{children}</a>
  ),
}))
vi.mock('./AppLive', () => ({
  AppLive: ({ name }: { name: string }) => <p>live {name}</p>,
}))
vi.mock('./useExtraSteps', () => ({
  useExtraSteps: () => ['email', 'git', 'backups', 'invite'],
}))
vi.mock('./useStepDone', () => ({ useStepDone: () => new Set(['email']) }))

import { FinishStep } from './FinishStep'

const goTo = vi.fn()
const update = vi.fn()

function show(run: OnboardingRun, intent: 'code' | 'look') {
  render(
    <Wrap>
      <OnboardingFlowContext.Provider
        value={flowValue({ run, intent, goTo, update })}
      >
        <FinishStep />
      </OnboardingFlowContext.Provider>
    </Wrap>,
  )
}

describe('FinishStep', () => {
  beforeEach(() => {
    goTo.mockClear()
    update.mockClear()
  })

  it('shows the app deployed in this run', () => {
    show({ app: { name: 'web', at: 1 } }, 'code')
    expect(screen.getByText('live web')).toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: 'Deploy your first app' }),
    ).toBeNull()
  })

  it('switches to a path with a deploy step when nothing runs yet', () => {
    show({}, 'look')
    fireEvent.click(
      screen.getByRole('button', { name: 'Deploy your first app' }),
    )
    expect(update).toHaveBeenCalledWith({ intent: 'ready' })
    expect(goTo).toHaveBeenCalledWith('app')
  })

  it('opens the optional steps and says which can still be added', () => {
    show({}, 'code')
    fireEvent.click(screen.getByRole('button', { name: /Backups/ }))
    expect(goTo).toHaveBeenCalledWith('backups')
    expect(screen.getAllByRole('img', { name: 'Set up' })).toHaveLength(1)
    expect(screen.getAllByText('Add').length).toBeGreaterThan(1)
  })
})

import { fireEvent, render, screen } from '@testing-library/react'
import { beforeEach, expect, it, vi } from 'vitest'
import { OnboardingFlowContext } from './onboardingContext'
import { flowValue } from './flowValue'
import { Wrap } from './onboardingTestKit'
import type { SetupTask } from './useSetupTasks'

let tasks: SetupTask[] = []
vi.mock('./useSetupTasks', () => ({ useSetupTasks: () => tasks }))
vi.mock('./useStepDone', () => ({ useStepDone: () => new Set(['backups']) }))
vi.mock('./useExtraSteps', () => ({
  useExtraSteps: () => ['email', 'extensions', 'backups', 'invite'],
}))

import ExtrasStep from './ExtrasStep'

const goTo = vi.fn()
const show = () =>
  render(
    <Wrap>
      <OnboardingFlowContext.Provider value={flowValue({ goTo })}>
        <ExtrasStep />
      </OnboardingFlowContext.Provider>
    </Wrap>,
  )
const install = (state: SetupTask['state']): SetupTask => ({
  id: 'extension-x',
  label: 'Install x',
  state,
  step: 'extensions',
})

beforeEach(() => {
  tasks = []
  goTo.mockClear()
})

it('groups the extras, says how each stands and opens the chosen one', () => {
  tasks = [install('running')]
  show()
  for (const name of ['Connect', 'Protect', 'More'])
    expect(screen.getByRole('region', { name })).toBeInTheDocument()
  expect(
    screen.getByRole('button', { name: /Extensions.*Running/ }),
  ).toBeInTheDocument()
  expect(
    screen.getByRole('button', { name: /Backups.*Done/ }),
  ).toBeInTheDocument()
  fireEvent.click(screen.getByRole('button', { name: /Email.*Not set up/ }))
  expect(goTo).toHaveBeenCalledWith('email')
})

it('says when something that ran in the background failed', () => {
  tasks = [install('failed')]
  show()
  expect(
    screen.getByRole('button', { name: /Extensions.*Failed/ }),
  ).toBeInTheDocument()
})

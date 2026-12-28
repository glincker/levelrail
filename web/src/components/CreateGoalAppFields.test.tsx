import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import { goalById } from '../lib/createGoals'
import { CreateGoalAppFields } from './CreateGoalAppFields'

vi.mock('@tanstack/react-router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@tanstack/react-router')>()
  return { ...actual, useNavigate: () => vi.fn() }
})

function renderForm() {
  const goal = goalById('website')
  if (!goal) throw new Error('website goal missing')
  return render(
    <AllI18n>
      <QueryClientProvider client={createTestQueryClient()}>
        <CreateGoalAppFields
          goal={goal}
          open
          onCreated={vi.fn()}
          onAdvanced={vi.fn()}
        />
      </QueryClientProvider>
    </AllI18n>,
  )
}

describe('CreateGoalAppFields', () => {
  beforeEach(() => {
    window.localStorage.clear()
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve({ ok: false, status: 404 } as Response)),
    )
  })
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('says which port the app must listen on and checks the name live', async () => {
    const user = userEvent.setup()
    renderForm()

    expect(
      screen.getByText('The port your app listens on inside its container', {
        exact: false,
      }),
    ).toBeInTheDocument()
    await user.type(screen.getByLabelText('Name'), 'My App')
    expect(screen.getByRole('button', { name: /my-app/ })).toBeInTheDocument()
  })

  it('keeps typed values after the step is left and reopened', async () => {
    const user = userEvent.setup()
    const first = renderForm()
    await user.type(screen.getByLabelText('Image'), 'nginx:1.27')
    await vi.waitFor(
      () => {
        expect(
          window.localStorage.getItem('app-create-goal-website-draft:anon'),
        ).toContain('nginx:1.27')
      },
      { timeout: 3000 },
    )
    first.unmount()

    renderForm()
    expect(screen.getByLabelText('Image')).toHaveValue('nginx:1.27')
  })
})

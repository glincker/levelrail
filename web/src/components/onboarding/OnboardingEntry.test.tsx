import { render, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { MeOnboarding } from '../../queries/meOnboarding'
import { Wrap } from './onboardingTestKit'

let current: MeOnboarding | null
const loaded = vi.fn()

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children, to }: { children: React.ReactNode; to: string }) => (
    <a href={to}>{children}</a>
  ),
}))
vi.mock('../../queries/meOnboarding', async (orig) => ({
  ...(await orig<typeof import('../../queries/meOnboarding')>()),
  useMeOnboarding: () => ({ data: current, isPending: false }),
  useResetOnboarding: () => ({ mutate: vi.fn(), isPending: false }),
}))
vi.mock('../LoginShell', () => ({
  LoginShell: ({ children }: { children: React.ReactNode }) => (
    <main>{children}</main>
  ),
}))
vi.mock('./OnboardingFlow', () => {
  loaded()
  return { OnboardingFlow: () => <p>flow</p> }
})

import { OnboardingEntry } from './OnboardingEntry'

const at = (state: MeOnboarding['state']): MeOnboarding => ({
  state,
  current_step: '',
  flow_version: 1,
  enabled: true,
})
const open = () =>
  render(<OnboardingEntry onLeave={vi.fn()} />, { wrapper: Wrap })

beforeEach(() => loaded.mockClear())

describe('OnboardingEntry', () => {
  it('never loads the first run for an account that is done, or a server without it', () => {
    current = null
    const none = open()
    expect(screen.getByText(/not available on this server/i)).toBeTruthy()
    none.unmount()
    current = at('completed')
    open()
    expect(screen.getByRole('link')).toBeTruthy()
    expect(loaded).not.toHaveBeenCalled()
  })

  it('keeps an open flow on screen while finishing is saved', async () => {
    current = at('in_progress')
    const view = open()
    expect(await screen.findByText('flow')).toBeTruthy()
    current = at('completed')
    view.rerender(<OnboardingEntry onLeave={vi.fn()} />)
    expect(screen.getByText('flow')).toBeTruthy()
  })
})

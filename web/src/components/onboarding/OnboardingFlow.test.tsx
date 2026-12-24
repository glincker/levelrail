import { fireEvent, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { MeOnboarding } from '../../queries/meOnboarding'
import { Wrap } from './onboardingTestKit'

const mutate =
  vi.fn<(update: unknown, opts?: { onSuccess?: () => void }) => void>()
const leave = vi.fn()
let root: boolean | undefined = true
let current: MeOnboarding | null

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children, to }: { children: React.ReactNode; to: string }) => (
    <a href={to}>{children}</a>
  ),
  CatchBoundary: ({ children }: { children: React.ReactNode }) => (
    <>{children}</>
  ),
}))
vi.mock('../../hooks/useIsRoot', () => ({
  useRootAnswer: () => ({ root, failed: false, retry: vi.fn() }),
}))
vi.mock('../../queries/meOnboarding', async (orig) => ({
  ...(await orig<typeof import('../../queries/meOnboarding')>()),
  useMeOnboarding: () => ({ data: current, isPending: false }),
  useSetOnboarding: () => ({ mutate, isPending: false }),
  useResetOnboarding: () => ({ mutate: vi.fn(), isPending: false }),
}))
vi.mock('./ProfileStep', () => ({ ProfileStep: () => <p>profile body</p> }))
vi.mock('./PreferencesStep', () => ({
  PreferencesStep: () => <p>preferences body</p>,
}))
vi.mock('./UsageStep', () => ({ default: () => <p>usage body</p> }))
vi.mock('./TourStep', () => ({ TourStep: () => <p>tour body</p> }))
vi.mock('./SigninStep', () => ({ default: () => <p>signin body</p> }))
let done = new Set<string>()
vi.mock('./useStepDone', () => ({ useStepDone: () => done }))

import { OnboardingFlow } from './OnboardingFlow'

const onboarding = (over: Partial<MeOnboarding>): MeOnboarding => ({
  state: 'not_started',
  current_step: '',
  flow_version: 1,
  enabled: true,
  ...over,
})

const fetchMock =
  vi.fn<(url: string, init?: RequestInit) => Promise<Response>>()

beforeEach(() => {
  mutate.mockClear()
  leave.mockClear()
  root = true
  done = new Set()
  fetchMock.mockReset()
  fetchMock.mockImplementation((_url: string, init?: RequestInit) =>
    Promise.resolve(
      new Response(
        init?.method === 'PUT'
          ? typeof init.body === 'string'
            ? init.body
            : ''
          : JSON.stringify({
              timezone: '',
              language: '',
              theme: '',
              landing_page: '',
              gravatar: false,
            }),
        { status: 200, headers: { 'Content-Type': 'application/json' } },
      ),
    ),
  )
  vi.stubGlobal('fetch', fetchMock)
})

describe('OnboardingFlow', () => {
  it('renders nothing of the flow when the server has none', () => {
    current = null
    render(<OnboardingFlow onLeave={leave} />, { wrapper: Wrap })
    expect(screen.getByText(/not available on this server/i)).toBeTruthy()
    expect(screen.queryByRole('button', { name: 'Start' })).toBeNull()
  })

  it('opens a new account on the profile step', () => {
    current = onboarding({})
    render(<OnboardingFlow onLeave={leave} />, { wrapper: Wrap })
    expect(screen.getByRole('heading', { name: 'Your profile' })).toBeTruthy()
    expect(screen.queryByRole('button', { name: 'Back' })).toBeNull()
  })

  it('goes forward and back and records the step', async () => {
    current = onboarding({
      state: 'in_progress',
      current_step: 'preferences',
    })
    render(<OnboardingFlow onLeave={leave} />, { wrapper: Wrap })
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }))
    expect(mutate.mock.calls[0]?.[0]).toEqual({
      state: 'in_progress',
      current_step: 'usage',
    })
    expect(await screen.findByText('usage body')).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: 'Back' }))
    expect(mutate.mock.calls[1]?.[0]).toEqual({
      state: 'in_progress',
      current_step: 'preferences',
    })
  })

  it('waits for the account role before showing any step', () => {
    root = undefined
    current = onboarding({ state: 'in_progress', current_step: 'server' })
    render(<OnboardingFlow onLeave={leave} />, { wrapper: Wrap })
    expect(screen.queryByRole('button', { name: 'Continue' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'Finish' })).toBeNull()
    expect(mutate).not.toHaveBeenCalled()
  })

  it('gives an invited user the short flow', () => {
    root = false
    current = onboarding({ state: 'in_progress', current_step: 'tour' })
    render(<OnboardingFlow onLeave={leave} />, { wrapper: Wrap })
    expect(screen.getByText('tour body')).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Finish' })).toBeTruthy()
  })

  it('resumes at the stored step', () => {
    current = onboarding({ state: 'in_progress', current_step: 'preferences' })
    render(<OnboardingFlow onLeave={leave} />, { wrapper: Wrap })
    expect(screen.getByText('preferences body')).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Back' })).toBeTruthy()
  })

  it('skip snoozes and leaves to the dashboard', () => {
    current = onboarding({ state: 'in_progress', current_step: 'profile' })
    render(<OnboardingFlow onLeave={leave} />, { wrapper: Wrap })
    fireEvent.click(screen.getByRole('button', { name: 'Finish later' }))
    const call = mutate.mock.calls[0]
    expect(call?.[0]).toEqual({ state: 'snoozed', current_step: 'profile' })
    call?.[1]?.onSuccess?.()
    expect(leave).toHaveBeenCalled()
  })

  it('marks only server-confirmed steps done and offers to skip the rest', () => {
    current = onboarding({ state: 'in_progress', current_step: 'signin' })
    const first = render(<OnboardingFlow onLeave={leave} />, { wrapper: Wrap })
    expect(screen.getByRole('button', { name: 'Skip this step' })).toBeTruthy()
    expect(screen.queryByRole('button', { name: /, done$/ })).toBeNull()
    first.unmount()
    done = new Set(['signin'])
    render(<OnboardingFlow onLeave={leave} />, { wrapper: Wrap })
    expect(screen.getByRole('button', { name: 'Continue' })).toBeTruthy()
    expect(screen.getByRole('button', { name: /Sign-in, done/ })).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: /Profile/ }))
    expect(mutate.mock.calls[0]?.[0]).toEqual({
      state: 'in_progress',
      current_step: 'profile',
    })
  })

  it('finishes with completed', () => {
    current = onboarding({ state: 'in_progress', current_step: 'finish' })
    render(<OnboardingFlow onLeave={leave} />, { wrapper: Wrap })
    fireEvent.click(screen.getByRole('button', { name: 'Finish' }))
    expect(mutate.mock.calls[0]?.[0]).toEqual({ state: 'completed' })
  })

  it('moves focus to the step heading after a keyboard Continue', async () => {
    current = onboarding({
      state: 'in_progress',
      current_step: 'preferences',
    })
    const user = userEvent.setup()
    render(<OnboardingFlow onLeave={leave} />, { wrapper: Wrap })
    screen.getByRole('button', { name: 'Continue' }).focus()
    await user.keyboard('{Enter}')
    expect(document.activeElement).toBe(
      screen.getByRole('heading', { name: 'How will you use Levelrail?' }),
    )
  })
})

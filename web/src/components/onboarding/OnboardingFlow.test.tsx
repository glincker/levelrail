import { fireEvent, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { MeOnboarding } from '../../queries/meOnboarding'
import type { DoctorCheck } from '../../queries/systemDoctor'
import { Wrap } from './onboardingTestKit'

const mutate = vi.fn<(update: unknown) => Promise<void>>()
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
  useSetOnboarding: () => ({ mutateAsync: mutate, isPending: false }),
  useResetOnboarding: () => ({ mutate: vi.fn(), isPending: false }),
}))
vi.mock('./ProfileStep', () => ({ ProfileStep: () => <p>profile body</p> }))
vi.mock('./PreferencesStep', () => ({
  PreferencesStep: () => <p>preferences body</p>,
}))
vi.mock('./UsageStep', () => ({ default: () => <p>usage body</p> }))
vi.mock('./EmailStep', () => ({ default: () => <p>email body</p> }))
vi.mock('./InviteStep', async () => {
  const { useOnboardingFlow } = await import('./onboardingContext')
  return {
    default: function InviteStub() {
      const { draft, setDraft, goTo } = useOnboardingFlow()
      return (
        <button
          type="button"
          onClick={() => {
            setDraft({
              invite: { email: 'ada@exam', role: 'admin', made: [] },
              returnTo: 'invite',
            })
            goTo('email')
          }}
        >
          typed {draft.invite?.email ?? 'nothing'}
        </button>
      )
    },
  }
})
vi.mock('./TourStep', () => ({ TourStep: () => <p>tour body</p> }))
vi.mock('./SigninStep', () => ({ default: () => <p>signin body</p> }))
let done = new Set<string>()
vi.mock('./IntentStep', () => ({ IntentStep: () => <p>intent body</p> }))
vi.mock('./FinishStep', () => ({ FinishStep: () => <a href="/x">out</a> }))
vi.mock('./AppStep', () => ({ default: () => <a href="/x">connect</a> }))
vi.mock('./ServerCheckStep', () => ({ default: () => <p>server body</p> }))
vi.mock('./useRecommendedIntent', () => ({
  useRecommendedIntent: () => 'code',
}))
vi.mock('../../hooks/useBrand', () => ({
  useBrand: () => ({ ShortName: 'Levelrail', LogoSVG: '' }),
}))
vi.mock('../ThemeProvider', () => ({
  useTheme: () => ({ theme: 'dark', setTheme: vi.fn() }),
}))
vi.mock('../ThemeToggle', () => ({
  ThemeToggle: () => null,
  SignedOutThemeSelector: () => null,
}))
vi.mock('../language/HeaderLanguageSelect', () => ({
  HeaderLanguageSelect: () => null,
}))
vi.mock('./SetupTray', () => ({ SetupTray: () => null }))
vi.mock('./ExtrasStep', async () => {
  const { useOnboardingFlow } = await import('./onboardingContext')
  return {
    default: function HubStub() {
      const { goTo } = useOnboardingFlow()
      return (
        <button type="button" onClick={() => goTo('signin')}>
          open sign-in
        </button>
      )
    },
  }
})
vi.mock('./useExtraSteps', async () => {
  const { OPTIONAL_STEPS } =
    await vi.importActual<typeof import('./onboardingSteps')>(
      './onboardingSteps',
    )
  return { useExtraSteps: () => OPTIONAL_STEPS }
})
let live = false
vi.mock('./useRunApp', () => ({ useRunApp: () => ({ live }) }))
vi.mock('./AppLive', () => ({
  AppLive: ({ name }: { name: string }) => <p>watching {name}</p>,
}))
vi.mock('./LiveBurst', () => ({ LiveBurst: () => null }))
vi.mock('./useStepDone', () => ({ useStepDone: () => done }))

import { readRun, writeRun } from '../../lib/onboardingRun'
import { OnboardingFlow } from './OnboardingFlow'

const onboarding = (over: Partial<MeOnboarding>): MeOnboarding => ({
  state: 'not_started',
  current_step: '',
  flow_version: 1,
  enabled: true,
  ...over,
})

let checks: DoctorCheck[] = []
const fetchMock =
  vi.fn<(url: string, init?: RequestInit) => Promise<Response>>()

beforeEach(() => {
  mutate.mockReset()
  mutate.mockResolvedValue(undefined)
  window.localStorage.clear()
  leave.mockClear()
  root = true
  done = new Set()
  live = false
  checks = []
  fetchMock.mockReset()
  fetchMock.mockImplementation((url: string, init?: RequestInit) =>
    Promise.resolve(
      new Response(
        url.endsWith('/system/doctor')
          ? JSON.stringify({ ok: !checks.length, checks })
          : init?.method === 'PUT'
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
  it('opens a new admin on the question, preselected with the recommendation', () => {
    current = onboarding({})
    render(<OnboardingFlow onLeave={leave} />, { wrapper: Wrap })
    expect(screen.getByText('intent body')).toBeTruthy()
    expect(screen.queryByRole('button', { name: 'Back' })).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }))
    expect(readRun().intent).toBe('code')
  })

  it('goes forward and back and records the step', async () => {
    current = onboarding({ state: 'in_progress', current_step: 'profile' })
    render(<OnboardingFlow onLeave={leave} />, { wrapper: Wrap })
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }))
    expect(mutate.mock.calls[0]?.[0]).toEqual({
      state: 'in_progress',
      current_step: 'server',
    })
    expect(await screen.findByText('server body')).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: 'Back' }))
    expect(mutate.mock.calls[1]?.[0]).toEqual({
      state: 'in_progress',
      current_step: 'profile',
    })
  })

  it('opens an optional step from the hub, comes back to it and can end at any time', async () => {
    current = onboarding({ state: 'in_progress', current_step: 'extras' })
    render(<OnboardingFlow onLeave={leave} />, { wrapper: Wrap })
    fireEvent.click(await screen.findByRole('button', { name: 'open sign-in' }))
    expect(mutate.mock.calls.at(-1)?.[0]).toEqual({
      state: 'in_progress',
      current_step: 'signin',
    })
    expect(await screen.findByText('signin body')).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Finish setup' })).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: 'Do this later' }))
    expect(mutate.mock.calls.at(-1)?.[0]).toEqual({
      state: 'in_progress',
      current_step: 'extras',
    })
    fireEvent.click(screen.getByRole('button', { name: 'Finish setup' }))
    expect(mutate.mock.calls.at(-1)?.[0]).toEqual({
      state: 'in_progress',
      current_step: 'finish',
    })
  })

  it('keeps the required path short', () => {
    current = onboarding({ state: 'in_progress', current_step: 'profile' })
    render(<OnboardingFlow onLeave={leave} />, { wrapper: Wrap })
    expect(
      screen.getAllByRole('button', { name: /^Step \d+ of 8/ }),
    ).toHaveLength(8)
  })

  it('starts an older account on the hub, and later where it stopped', async () => {
    current = onboarding({ card: 'whats_new', current_step: 'welcome' })
    const first = render(<OnboardingFlow onLeave={leave} />, { wrapper: Wrap })
    expect(
      await screen.findByRole('button', { name: 'open sign-in' }),
    ).toBeTruthy()
    first.unmount()
    current = onboarding({
      card: 'whats_new',
      state: 'snoozed',
      current_step: 'server',
      started_at: '2026-01-01T00:00:00Z',
    })
    render(<OnboardingFlow onLeave={leave} />, { wrapper: Wrap })
    expect(await screen.findByText('server body')).toBeTruthy()
  })

  it('stays open for a link that connects something, and ends on a link after the finish', async () => {
    current = onboarding({ state: 'in_progress', current_step: 'app' })
    const first = render(<OnboardingFlow onLeave={leave} />, { wrapper: Wrap })
    fireEvent.click(await screen.findByRole('link', { name: 'connect' }))
    expect(mutate).not.toHaveBeenCalled()
    expect(readRun().away).toEqual({ providers: 0 })
    first.unmount()
    current = onboarding({ state: 'in_progress', current_step: 'finish' })
    render(<OnboardingFlow onLeave={leave} />, { wrapper: Wrap })
    expect(readRun().away).toBeUndefined()
    fireEvent.click(screen.getByRole('button', { name: 'See your setup' }))
    fireEvent.click(screen.getByRole('link', { name: 'out' }))
    expect(mutate.mock.calls[0]?.[0]).toEqual({ state: 'completed' })
  })

  it('waits for the account role before showing any step', () => {
    root = undefined
    current = onboarding({ state: 'in_progress', current_step: 'server' })
    render(<OnboardingFlow onLeave={leave} />, { wrapper: Wrap })
    expect(screen.queryByRole('button', { name: 'Continue' })).toBeNull()
    expect(
      screen.queryByRole('button', { name: 'Open the dashboard' }),
    ).toBeNull()
    expect(mutate).not.toHaveBeenCalled()
  })

  it('gives an invited user the short flow', () => {
    root = false
    current = onboarding({ state: 'in_progress', current_step: 'tour' })
    render(<OnboardingFlow onLeave={leave} />, { wrapper: Wrap })
    expect(screen.getByText('tour body')).toBeTruthy()
    expect(
      screen.getByRole('button', { name: 'Open the dashboard' }),
    ).toBeTruthy()
  })

  it('resumes at the stored step', async () => {
    current = onboarding({ state: 'in_progress', current_step: 'preferences' })
    render(<OnboardingFlow onLeave={leave} />, { wrapper: Wrap })
    expect(await screen.findByText('preferences body')).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Back' })).toBeTruthy()
  })

  it('leaves to the dashboard even when saving fails', () => {
    mutate.mockRejectedValue(new Error('offline'))
    current = onboarding({ state: 'in_progress', current_step: 'profile' })
    render(<OnboardingFlow onLeave={leave} />, { wrapper: Wrap })
    fireEvent.click(screen.getByRole('button', { name: 'Finish later' }))
    const call = mutate.mock.calls[0]
    expect(call?.[0]).toEqual({ state: 'snoozed', current_step: 'profile' })
    expect(leave).toHaveBeenCalled()
  })

  it('marks a deployed app done instead of offering to skip it', () => {
    current = onboarding({ state: 'in_progress', current_step: 'app' })
    const first = render(<OnboardingFlow onLeave={leave} />, { wrapper: Wrap })
    expect(screen.getByRole('button', { name: 'Do this later' })).toBeTruthy()
    first.unmount()
    writeRun({ intent: 'code', app: { name: 'web', at: 1 } })
    render(<OnboardingFlow onLeave={leave} />, { wrapper: Wrap })
    expect(screen.getByRole('button', { name: 'Continue' })).toBeTruthy()
    expect(screen.getByRole('button', { name: /Your app, done/ })).toBeTruthy()
  })

  it('follows a deployed app on a screen of its own before the optional steps', () => {
    writeRun({ intent: 'ready', app: { name: 'web', at: 1 } })
    current = onboarding({ state: 'in_progress', current_step: 'live' })
    const first = render(<OnboardingFlow onLeave={leave} />, { wrapper: Wrap })
    expect(screen.getByRole('heading', { name: 'Starting web' })).toBeTruthy()
    expect(screen.getByText('watching web')).toBeTruthy()
    first.unmount()
    live = true
    render(<OnboardingFlow onLeave={leave} />, { wrapper: Wrap })
    expect(screen.getByRole('heading', { name: 'web is live' })).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }))
    expect(mutate.mock.calls.at(-1)?.[0]).toEqual({
      state: 'in_progress',
      current_step: 'extras',
    })
  })

  it('leaves the live screen out while nothing was deployed', () => {
    current = onboarding({ state: 'in_progress', current_step: 'app' })
    render(<OnboardingFlow onLeave={leave} />, { wrapper: Wrap })
    expect(screen.queryByRole('button', { name: /Live app/ })).toBeNull()
  })

  it('does not count a step that was passed by as done', () => {
    done = new Set(['server'])
    current = onboarding({ state: 'in_progress', current_step: 'signin' })
    render(<OnboardingFlow onLeave={leave} />, { wrapper: Wrap })
    expect(screen.getByRole('button', { name: /: Server, done$/ })).toBeTruthy()
    expect(
      screen.getByRole('button', { name: /: Address, not set up$/ }),
    ).toBeTruthy()
    expect(
      screen
        .getByRole('button', { name: /: Extras$/ })
        .getAttribute('aria-current'),
    ).toBe('step')
  })

  it('opens a step that is already on as a full picture, with its form one click away', async () => {
    done = new Set(['signin'])
    current = onboarding({ state: 'in_progress', current_step: 'extras' })
    const { container } = render(<OnboardingFlow onLeave={leave} />, {
      wrapper: Wrap,
    })
    const layout = () =>
      container.querySelector('[data-layout]')?.getAttribute('data-layout')
    expect(layout()).toBe('art-right')
    fireEvent.click(await screen.findByRole('button', { name: 'open sign-in' }))
    expect(layout()).toBe('full')
    expect(screen.queryByText('signin body')).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'Review or change' }))
    expect(layout()).toBe('art-right')
    expect(await screen.findByText('signin body')).toBeTruthy()
  })

  it('comes back from email setup to the invite as it was left', async () => {
    current = onboarding({ state: 'in_progress', current_step: 'invite' })
    render(<OnboardingFlow onLeave={leave} />, { wrapper: Wrap })
    fireEvent.click(
      await screen.findByRole('button', { name: 'typed nothing' }),
    )
    expect(await screen.findByText('email body')).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: 'Back to invites' }))
    expect(
      await screen.findByRole('button', { name: 'typed ada@exam' }),
    ).toBeTruthy()
  })

  it('does not call setup ready while a server check fails, and opens the fix', async () => {
    checks = [
      {
        code: 'docker',
        name: 'Docker',
        status: 'fail',
        message: 'The Docker daemon does not answer.',
      },
    ]
    current = onboarding({ state: 'in_progress', current_step: 'finish' })
    render(<OnboardingFlow onLeave={leave} />, { wrapper: Wrap })
    expect(
      await screen.findByRole('heading', {
        name: 'Your server needs attention',
      }),
    ).toBeTruthy()
    expect(screen.getByText('The Docker daemon does not answer.')).toBeTruthy()
    expect(screen.queryByText('The dashboard is ready for you.')).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'Review and fix' }))
    expect(await screen.findByText('server body')).toBeTruthy()
  })

  it('calls setup done once the server checks pass', async () => {
    current = onboarding({ state: 'in_progress', current_step: 'finish' })
    render(<OnboardingFlow onLeave={leave} />, { wrapper: Wrap })
    expect(
      await screen.findByRole('heading', { name: 'You are set up' }),
    ).toBeTruthy()
  })

  it('finishes with completed', () => {
    current = onboarding({ state: 'in_progress', current_step: 'finish' })
    render(<OnboardingFlow onLeave={leave} />, { wrapper: Wrap })
    fireEvent.click(screen.getByRole('button', { name: 'Open the dashboard' }))
    expect(mutate.mock.calls[0]?.[0]).toEqual({ state: 'completed' })
  })

  it('moves focus to the step heading after a keyboard Continue', async () => {
    current = onboarding({
      state: 'in_progress',
      current_step: 'profile',
    })
    const user = userEvent.setup()
    render(<OnboardingFlow onLeave={leave} />, { wrapper: Wrap })
    screen.getByRole('button', { name: 'Continue' }).focus()
    await user.keyboard('{Enter}')
    expect(document.activeElement).toBe(
      screen.getByRole('heading', { name: 'Server check' }),
    )
  })
})

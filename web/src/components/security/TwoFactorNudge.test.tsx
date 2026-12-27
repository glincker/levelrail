import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import TwoFactorNudge from './TwoFactorNudge'
import { readRemindUntil } from './twoFactorNudgeStore'
import { createTestQueryClient } from '@/test/testQueryClient'
import { AllI18n } from '@/test/allI18n'
import { setStoredUsername, clearStoredUsername } from '../../lib/authStore'
import {
  leaveOnboarding,
  resetOnboardingTakeover,
} from '../../lib/onboardingTakeover'

const navigate = vi.fn()

vi.mock('../../hooks/useBrand', () => ({
  useBrand: () => ({ Name: 'Levelrail', ShortName: 'L', LogoSVG: '' }),
}))

vi.mock('@tanstack/react-router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@tanstack/react-router')>()
  return {
    ...actual,
    useNavigate: () => navigate,
    useRouterState: () => '/apps',
  }
})

interface Scenario {
  enabled: boolean
  available: boolean
  passkeys: number
}

interface Late {
  onboardingDelayMs?: number
  onboardingState?: string
  completedAt?: string
}

function stubApi({ enabled, available, passkeys }: Scenario, late: Late = {}) {
  vi.stubGlobal(
    'fetch',
    vi.fn((input: string) => {
      const url = input
      let body: unknown = {}
      let status = 200
      if (url.endsWith('/auth/session')) {
        body = {
          username: 'ada',
          display_name: 'Ada',
          has_password: true,
          email_verified: true,
          expires_at: '2099-01-01T00:00:00Z',
        }
      } else if (url.endsWith('/auth/2fa')) {
        body = { enabled, available, recovery_codes_remaining: 0 }
      } else if (url.endsWith('/auth/passkeys')) {
        body = Array.from({ length: passkeys }, (_, i) => ({ id: `p${i}` }))
      } else if (url.endsWith('/me/onboarding')) {
        if (late.onboardingState) {
          body = {
            enabled: true,
            state: late.onboardingState,
            completed_at: late.completedAt,
          }
        } else {
          status = 404
        }
        const resp = {
          ok: status === 200,
          status,
          json: () => Promise.resolve(body),
        } as Response
        return new Promise<Response>((r) =>
          setTimeout(() => r(resp), late.onboardingDelayMs ?? 0),
        )
      }
      return Promise.resolve({
        ok: status === 200,
        status,
        json: () => Promise.resolve(body),
      } as Response)
    }),
  )
}

function renderNudge() {
  const client = createTestQueryClient()
  const view = render(
    <AllI18n>
      <QueryClientProvider client={client}>
        <TwoFactorNudge />
      </QueryClientProvider>
    </AllI18n>,
  )
  return { client, view }
}

const OPEN: Scenario = { enabled: false, available: true, passkeys: 0 }
const KEY = 'dashboard-2fa-nudge-until:ada'

describe('TwoFactorNudge', () => {
  beforeEach(() => {
    window.localStorage.clear()
    navigate.mockClear()
    setStoredUsername('ada')
  })
  afterEach(() => {
    clearStoredUsername()
    resetOnboardingTakeover()
    vi.unstubAllGlobals()
  })

  it('shows for an account with no second factor', async () => {
    stubApi(OPEN)
    renderNudge()
    expect(
      await screen.findByRole('dialog', { name: /secure your account/i }),
    ).toBeInTheDocument()
  })

  it.each([
    ['leaving setup', true, {}],
    [
      'a reload after finishing setup',
      false,
      { onboardingState: 'completed', completedAt: new Date().toISOString() },
    ],
  ])('is a notice, not a dialog, after %s', async (_name, left, late) => {
    if (left) leaveOnboarding()
    stubApi(OPEN, late)
    renderNudge()
    expect(await screen.findByText(/secure your account/i)).toBeInTheDocument()
    expect(screen.queryByRole('dialog')).toBeNull()
    await userEvent.click(
      screen.getByRole('button', { name: /set up authenticator app/i }),
    )
    expect(navigate).toHaveBeenCalledWith({
      to: '/settings/account',
      hash: 'two-factor',
    })
  })

  it('is a dialog again when setup ended long ago', async () => {
    stubApi(OPEN, {
      onboardingState: 'completed',
      completedAt: '2020-01-01T00:00:00Z',
    })
    renderNudge()
    expect(await screen.findByRole('dialog')).toBeInTheDocument()
  })

  it('hides when 2FA is enabled', async () => {
    stubApi({ ...OPEN, enabled: true })
    renderNudge()
    await waitFor(() => expect(fetch).toHaveBeenCalled())
    await new Promise((r) => setTimeout(r, 50))
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('warns when recovery codes run low', async () => {
    stubApi({ ...OPEN, enabled: true })
    renderNudge()
    expect(
      await screen.findByText(/0 recovery codes left/i),
    ).toBeInTheDocument()
    await userEvent.click(
      screen.getByRole('button', { name: /get new codes/i }),
    )
    expect(navigate).toHaveBeenCalledWith({
      to: '/settings/account',
      hash: 'two-factor',
    })
    expect(readRemindUntil('ada')).toBeGreaterThan(Date.now())
  })

  it('hides when a passkey exists or 2FA is unavailable', async () => {
    stubApi({ ...OPEN, passkeys: 1 })
    renderNudge()
    await new Promise((r) => setTimeout(r, 50))
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('stays hidden until the remind time passes', async () => {
    window.localStorage.setItem(KEY, String(Date.now() + 60_000))
    stubApi(OPEN)
    renderNudge()
    await new Promise((r) => setTimeout(r, 50))
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('shows again once the remind time is in the past', async () => {
    window.localStorage.setItem(KEY, String(Date.now() - 1000))
    stubApi(OPEN)
    renderNudge()
    expect(await screen.findByRole('dialog')).toBeInTheDocument()
  })

  it('remind stores a future timestamp and closes', async () => {
    stubApi(OPEN)
    renderNudge()
    await userEvent.click(
      await screen.findByRole('button', { name: /remind me in 1 day/i }),
    )
    expect(readRemindUntil('ada')).toBeGreaterThan(Date.now())
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  })

  it('a click outside does not close it or snooze it', async () => {
    stubApi(OPEN)
    renderNudge()
    await screen.findByRole('dialog', { name: /secure your account/i })
    await userEvent.click(document.body)
    expect(screen.getByRole('dialog')).toBeInTheDocument()
    expect(readRemindUntil('ada')).toBe(0)
  })

  it('setup navigates to the 2FA card', async () => {
    stubApi(OPEN)
    renderNudge()
    await userEvent.click(
      await screen.findByRole('button', { name: /set up authenticator app/i }),
    )
    expect(navigate).toHaveBeenCalledWith({
      to: '/settings/account',
      hash: 'two-factor',
    })
  })

  it('setup also navigates from the design preview', async () => {
    window.history.replaceState(null, '', '/apps?preview=2fa')
    try {
      stubApi({ ...OPEN, enabled: true })
      renderNudge()
      await userEvent.click(
        await screen.findByRole('button', {
          name: /set up authenticator app/i,
        }),
      )
      expect(navigate).toHaveBeenCalledWith({
        to: '/settings/account',
        hash: 'two-factor',
      })
      expect(readRemindUntil('ada')).toBe(0)
    } finally {
      window.history.replaceState(null, '', '/')
    }
  })

  it('a dot picks its slide', async () => {
    stubApi(OPEN)
    renderNudge()
    const dot = await screen.findByRole('button', {
      name: /enter the code and you are in/i,
    })
    expect(dot).not.toHaveAttribute('aria-current')
    await userEvent.click(dot)
    expect(dot).toHaveAttribute('aria-current', 'step')
  })

  it('loops with the pointer over it and stops only when paused', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    try {
      stubApi(OPEN)
      const { client, view } = renderNudge()
      const phone = await screen.findByRole('button', {
        name: /your phone shows a new code/i,
      })
      // A mouse click on a dot hovers and focuses it; neither may freeze the story.
      fireEvent.mouseEnter(phone)
      fireEvent.click(phone)
      act(() => phone.focus())
      const first = screen.getByRole('button', { name: /a stolen password/i })
      act(() => {
        vi.advanceTimersByTime(12_100)
      })
      expect(first).toHaveAttribute('aria-current', 'step')
      act(() => {
        vi.advanceTimersByTime(6000)
      })
      expect(phone).toHaveAttribute('aria-current', 'step')
      fireEvent.click(screen.getByRole('button', { name: /pause animation/i }))
      act(() => {
        vi.advanceTimersByTime(20_000)
      })
      expect(phone).toHaveAttribute('aria-current', 'step')
      view.unmount()
      client.clear()
    } finally {
      vi.useRealTimers()
    }
  })

  it('rests on the phone slide with no pause control under reduced motion', async () => {
    document.documentElement.dataset.motion = 'on'
    try {
      stubApi(OPEN)
      renderNudge()
      expect(
        await screen.findByRole('button', {
          name: /your phone shows a new code/i,
        }),
      ).toHaveAttribute('aria-current', 'step')
      expect(
        screen.queryByRole('button', { name: /pause animation/i }),
      ).toBeNull()
    } finally {
      delete document.documentElement.dataset.motion
    }
  })

  it('remind sets a 24 hour snooze', async () => {
    stubApi(OPEN)
    renderNudge()
    const before = Date.now()
    await userEvent.click(
      await screen.findByRole('button', { name: /remind me in 1 day/i }),
    )
    const until = readRemindUntil('ada')
    const day = 24 * 3_600_000
    expect(until).toBeGreaterThanOrEqual(before + day)
    expect(until).toBeLessThanOrEqual(Date.now() + day)
  })

  it('waits for another open dialog to close before showing', async () => {
    const other = document.createElement('div')
    other.setAttribute('role', 'dialog')
    document.body.appendChild(other)
    stubApi(OPEN)
    renderNudge()
    await waitFor(() => expect(fetch).toHaveBeenCalled())
    await new Promise((r) => setTimeout(r, 50))
    expect(
      screen.queryByRole('dialog', { name: /secure your account/i }),
    ).toBeNull()
    act(() => {
      other.remove()
    })
    expect(
      await screen.findByRole('dialog', { name: /secure your account/i }),
    ).toBeInTheDocument()
  })

  it('leaves no timers behind after unmount', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    try {
      stubApi(OPEN)
      const { client, view } = renderNudge()
      await screen.findByRole('dialog', { name: /secure your account/i })
      view.unmount()
      client.clear()
      // Radix focus-scope cleanup queues one zero-delay timeout; an interval would outlive it.
      act(() => {
        vi.advanceTimersByTime(100)
      })
      expect(vi.getTimerCount()).toBe(0)
    } finally {
      vi.useRealTimers()
    }
  })

  it('does not flash when the onboarding card resolves late', async () => {
    stubApi(OPEN, { onboardingDelayMs: 150, onboardingState: 'in_progress' })
    renderNudge()
    await new Promise((r) => setTimeout(r, 400))
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('stays open when a refetch returns the same data', async () => {
    stubApi(OPEN)
    const { client } = renderNudge()
    await screen.findByRole('dialog', { name: /secure your account/i })
    await act(async () => {
      await client.refetchQueries()
    })
    expect(screen.getByRole('dialog')).toBeInTheDocument()
  })

  it('does not hide when another dialog opens after it showed', async () => {
    stubApi(OPEN)
    renderNudge()
    await screen.findByRole('dialog', { name: /secure your account/i })
    const other = document.createElement('div')
    other.setAttribute('role', 'dialog')
    document.body.appendChild(other)
    await new Promise((r) => setTimeout(r, 50))
    expect(
      screen.getByRole('dialog', { name: /secure your account/i }),
    ).toBeInTheDocument()
    other.remove()
  })
})

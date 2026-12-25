import { QueryClient } from '@tanstack/react-query'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { setStoredUsername } from './authStore'
import { writeRun } from './onboardingRun'
import {
  leaveOnboarding,
  onboardingTakesOver,
  resetOnboardingTakeover,
} from './onboardingTakeover'

const fetchMock = vi.fn<() => Promise<Response>>()
const answer = (body: unknown, status = 200) =>
  fetchMock.mockImplementation(() =>
    Promise.resolve(new Response(JSON.stringify(body), { status })),
  )
const open = {
  state: 'not_started',
  current_step: '',
  flow_version: 1,
  enabled: true,
  auto_open: true,
}
const ask = (path = '/') =>
  onboardingTakesOver(
    new QueryClient({ defaultOptions: { queries: { retry: false } } }),
    path,
  )

beforeEach(() => {
  window.localStorage.clear()
  resetOnboardingTakeover()
  fetchMock.mockReset()
  vi.stubGlobal('fetch', fetchMock)
})
afterEach(() => vi.useRealTimers())

describe('onboardingTakesOver', () => {
  it('takes over any page of a new account, but not its own', async () => {
    answer(open)
    expect(await ask('/apps')).toBe(true)
    expect(await ask('/welcome')).toBe(false)
  })

  it('never returns after leaving, even when saving that failed', async () => {
    answer(open)
    leaveOnboarding()
    expect(await ask()).toBe(false)
  })

  it('lets a connect page through while the user is away', async () => {
    answer(open)
    writeRun({ away: { providers: 0 } })
    expect(await ask('/settings/github-app')).toBe(false)
  })

  it('asks a finished account only once', async () => {
    answer({ ...open, state: 'completed', auto_open: false })
    expect(await ask()).toBe(false)
    expect(await ask()).toBe(false)
    expect(fetchMock).toHaveBeenCalledTimes(1)
  })

  it('opens the dashboard when the check fails or hangs', async () => {
    answer({ error: 'down' }, 500)
    expect(await ask()).toBe(false)
    vi.useFakeTimers()
    fetchMock.mockImplementation(() => new Promise(() => undefined))
    const pending = ask()
    await vi.runAllTimersAsync()
    expect(await pending).toBe(false)
  })

  it('still opens when a busy new server answers after some seconds', async () => {
    vi.useFakeTimers()
    fetchMock.mockImplementation(
      () =>
        new Promise((resolve) => {
          setTimeout(() => resolve(new Response(JSON.stringify(open))), 4000)
        }),
    )
    const pending = ask()
    await vi.runAllTimersAsync()
    expect(await pending).toBe(true)
  })

  it('opens once the server setting is turned on again', async () => {
    answer({ ...open, enabled: false, auto_open: false })
    expect(await ask()).toBe(false)
    answer(open)
    expect(await ask()).toBe(true)
  })

  it('does not let one user settle another in a shared browser', async () => {
    setStoredUsername('ann')
    answer({ ...open, state: 'completed', auto_open: false })
    expect(await ask()).toBe(false)
    setStoredUsername('ben')
    answer(open)
    expect(await ask()).toBe(true)
  })
})

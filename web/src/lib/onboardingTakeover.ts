import type { QueryClient } from '@tanstack/react-query'
import { meOnboardingQueryOptions } from '../queries/meOnboarding'
import {
  isOnboardingSettled,
  markOnboardingSettled,
  readRun,
} from './onboardingRun'

export const ONBOARDING_PATH = '/welcome'

// Long enough for a new, busy server and one retry; settled accounts never wait.
const DEFAULT_TIMEOUT_MS = 8000
const TIMEOUT_MS =
  Number(import.meta.env.VITE_ONBOARDING_CHECK_TIMEOUT_MS) || DEFAULT_TIMEOUT_MS

// Leaving lasts for this page load, even when saving "finish later" failed.
let left = false

export function leaveOnboarding(): void {
  left = true
}

/** hasLeftOnboarding is true from finishing or skipping setup until the next page load. */
export function hasLeftOnboarding(): boolean {
  return left
}

export function resetOnboardingTakeover(): void {
  left = false
}

/**
 * True when a new account must see the first run instead of the page it asked for.
 * Runs before any page loader, so the dashboard and its reads never start. A slow
 * or failing answer lets the page through: setup is never a lock.
 */
export async function onboardingTakesOver(
  queryClient: QueryClient,
  pathname: string,
): Promise<boolean> {
  if (left || pathname === ONBOARDING_PATH || isOnboardingSettled())
    return false
  if (readRun().away) return false
  let timer: ReturnType<typeof setTimeout> | undefined
  const late = new Promise<undefined>((resolve) => {
    timer = setTimeout(() => resolve(undefined), TIMEOUT_MS)
  })
  const data = await Promise.race([
    queryClient
      .ensureQueryData(meOnboardingQueryOptions())
      .catch(() => undefined),
    late,
  ])
  clearTimeout(timer)
  if (data === undefined) return false
  if (data?.enabled && data.auto_open) return true
  // Turned off on the server is not final for the account, so only a finished flow is remembered.
  if (data?.enabled) markOnboardingSettled()
  return false
}

// ref: 736742c99b42

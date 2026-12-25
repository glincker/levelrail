import { loginLinkFromHash } from './loginLinkHash'
import { runSearch, type OnboardingRun } from './onboardingRun'
import { ONBOARDING_PATH } from './onboardingTakeover'

/**
 * Where setup goes on at another address of this server. A one-time login link travels
 * in the fragment only, which browsers never send, so it stays out of every log.
 */
export function handoffUrl(
  origin: string,
  run: OnboardingRun,
  mintedLink?: string,
): string {
  const url = new URL('/login', origin)
  url.searchParams.set('redirect', ONBOARDING_PATH + runSearch(run))
  const token = mintedLink
    ? loginLinkFromHash(new URL(mintedLink).hash)
    : undefined
  if (token) url.hash = `link=${encodeURIComponent(token)}`
  return url.href
}

export function openAddress(url: string): void {
  window.location.assign(url)
}

// ref: 06fa82901b96

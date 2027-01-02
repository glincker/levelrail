import { useEffect } from 'react'
import { syncRememberCookie } from './rememberChoice'

const RENEW_MS = 5 * 60_000

/** Keeps the choice cookie alive for as long as a sign-in form is open, whichever step it is on. */
export function useRememberCookie(days: number): void {
  useEffect(() => {
    if (days <= 0) return
    syncRememberCookie()
    const timer = window.setInterval(syncRememberCookie, RENEW_MS)
    // A sleeping laptop skips timers, so renew again when the page is looked at.
    document.addEventListener('visibilitychange', syncRememberCookie)
    return () => {
      window.clearInterval(timer)
      document.removeEventListener('visibilitychange', syncRememberCookie)
    }
  }, [days])
}

// ref: d74e614247fe

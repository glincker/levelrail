// A preference, not a credential: the server reads and clears it at sign-in and
// ignores it when remembering is turned off (internal/api/session_limits.go).
const COOKIE = 'remember_session'
// Long enough for a provider round trip, short enough not to outlive the choice.
const MAX_AGE_SECONDS = 900
// Only the untick is kept, since the box starts ticked.
const OFF_KEY = 'levelrail.remember.off'

let offThisPage = false

export function readRemember(): boolean {
  try {
    return window.localStorage.getItem(OFF_KEY) !== '1'
  } catch {
    return !offThisPage
  }
}

export function syncRememberCookie(): void {
  const on = readRemember()
  const secure = window.location.protocol === 'https:' ? '; Secure' : ''
  document.cookie = `${COOKIE}=${on ? '1' : ''}; Path=/; Max-Age=${on ? MAX_AGE_SECONDS : 0}; SameSite=Lax${secure}`
}

export function writeRemember(on: boolean): void {
  offThisPage = !on
  try {
    if (on) window.localStorage.removeItem(OFF_KEY)
    else window.localStorage.setItem(OFF_KEY, '1')
  } catch {
    // Blocked storage: the choice holds for this page only.
  }
  syncRememberCookie()
}

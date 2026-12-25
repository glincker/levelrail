// A preference, not a credential: the server reads and clears it at sign-in and
// ignores it when remembering is turned off (internal/api/session_limits.go).
const COOKIE = 'remember_session'
// Long enough for a second factor or a provider round trip, short enough not to outlive the choice.
const MAX_AGE_SECONDS = 900

export function readRemember(): boolean {
  return document.cookie.split('; ').includes(`${COOKIE}=1`)
}

export function writeRemember(on: boolean): void {
  const secure = window.location.protocol === 'https:' ? '; Secure' : ''
  document.cookie = `${COOKIE}=${on ? '1' : ''}; Path=/; Max-Age=${on ? MAX_AGE_SECONDS : 0}; SameSite=Lax${secure}`
}

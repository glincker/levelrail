const SESSION_LINK_KEY = 'session_link'

/** The fragment the desktop app watches for to sign this window in. */
export const DESKTOP_SIGNIN_HASH = 'lr-desktop-signin'

/** sessionLinkFromHash reads a one-time #session_link=<token> fragment, which never reaches a server or access log. */
export function sessionLinkFromHash(hash: string): string | undefined {
  const token = new URLSearchParams(hash.replace(/^#/, '')).get(
    SESSION_LINK_KEY,
  )
  return token ? token : undefined
}

/** isDesktopShell reports whether the desktop app injected its marker. */
export function isDesktopShell(): boolean {
  return Boolean(
    (window as Window & { __LEVELRAIL_DESKTOP__?: unknown })
      .__LEVELRAIL_DESKTOP__,
  )
}

/** requestDesktopSignIn sets the fragment again even when it is already there. */
export function requestDesktopSignIn(): void {
  window.history.replaceState(
    null,
    '',
    window.location.pathname + window.location.search,
  )
  window.location.hash = DESKTOP_SIGNIN_HASH
}

// ref: a3805ed34f5d

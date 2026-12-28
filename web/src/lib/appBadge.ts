type BadgeNavigator = Navigator & {
  setAppBadge?: (count: number) => Promise<void>
  clearAppBadge?: () => Promise<void>
}

/** Puts the unread count on the installed app icon; does nothing where unsupported. */
export function setAppBadge(count: number): void {
  if (typeof navigator === 'undefined') return
  const nav = navigator as BadgeNavigator
  const done = count > 0 ? nav.setAppBadge?.(count) : nav.clearAppBadge?.()
  // A browser may refuse the badge, which must not surface as an error.
  done?.catch(() => undefined)
}

// ref: b0ac636ede66

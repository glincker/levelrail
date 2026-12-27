// This is a navigation shortcut. The authenticated phone still chooses the
// request and enters the matching number. Never encode the current URL.
export function approvalDestination(origin: string) {
  const url = new URL('/approve-sign-in', origin)
  const host = url.hostname.replace(/\.$/, '')
  if (
    url.protocol !== 'https:' ||
    /(^|\.)localhost$|^127\.|^0\.0\.0\.0$|^\[::1?\]$/.test(host)
  )
    return null
  return url
}

// ref: 7f77e38a9487

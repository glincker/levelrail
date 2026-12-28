import { looksLikeMac } from './installAgent'

/**
 * The link that opens the desktop app on this server, or null where there is none to
 * open. It carries only the host: never a pairing code or token.
 */
export function appDeepLink(
  serverUrl: string,
  userAgent: string = navigator.userAgent,
): string | null {
  let url: URL
  try {
    url = new URL(serverUrl)
  } catch {
    return null
  }
  if (url.protocol !== 'https:') return null
  if (!appAccepts(url.hostname)) return null
  // iPhone and iPad agents also say "like Mac OS X".
  if (/iPhone|iPad|iPod|Android/i.test(userAgent)) return null
  if (/Windows/i.test(userAgent)) return `lrail://connect/${url.host}`
  return looksLikeMac(userAgent) ? `levelrail://connect/${url.host}` : null
}

// The app refuses IPv6, punycode, underscores and a trailing dot, so offer no dead button.
function appAccepts(hostname: string): boolean {
  if (!/^[a-z0-9.-]+$/.test(hostname) || hostname.endsWith('.')) return false
  return !hostname.split('.').some((label) => label.startsWith('xn--'))
}

/** True when the CLI refuses to sign in to this address without --insecure-http. */
export function needsInsecureHttp(serverUrl: string): boolean {
  return /^http:\/\/(?!(localhost|127\.0\.0\.1|\[::1\])([:/]|$))/i.test(
    serverUrl,
  )
}

// ref: 970f744d33df

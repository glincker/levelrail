// The server reads a generic webhook's bearer token from the URL fragment, which is never sent over HTTP.
export function withAuthToken(url: string, token: string): string {
  const secret = token.trim()
  if (!secret) return url.trim()
  const base = url.trim().split('#')[0] ?? ''
  return `${base}#auth=${encodeURIComponent(secret)}`
}

export function isMaskedTarget(url: string): boolean {
  return url === '(hidden)' || url.endsWith('/(hidden)')
}

// ref: 40d39b2ebc8c

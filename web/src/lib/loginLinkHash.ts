/** loginLinkFromHash reads a one-time #link=<token> fragment, which never reaches a server or access log. */
export function loginLinkFromHash(hash: string): string | undefined {
  const token = new URLSearchParams(hash.replace(/^#/, '')).get('link')
  return token ? token : undefined
}

// ref: 090aa234818a

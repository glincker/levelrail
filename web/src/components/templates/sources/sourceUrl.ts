/** True for ssh:// and user@host:path addresses, which need a deploy key. */
export function isSshUrl(url: string): boolean {
  const u = url.trim()
  return u.startsWith('ssh://') || /^[\w.-]+@[\w.-]+:/.test(u)
}

/** Suggests a valid source name (lowercase, digits, dashes) from the repository address. */
export function nameFromUrl(url: string): string {
  const last = url
    .trim()
    .replace(/\/+$/, '')
    .replace(/\.git$/, '')
    .split(/[/:]/)
    .pop()
  return (last ?? '')
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .slice(0, 40)
    .replace(/^-+|-+$/g, '')
}

// ref: 044b86ac2634

export type DockerErrorKind = 'timeout' | 'notRunning' | 'other' | 'unknown'

export interface DockerErrorInfo {
  kind: DockerErrorKind
  /** The raw error with URL-encoded socket paths decoded. */
  decoded: string
}

// The daemon error embeds the socket path percent-encoded inside a URL.
export function decodeDockerError(raw: string): string {
  return raw.replace(/(?:%[0-9A-Fa-f]{2})+/g, (run) => {
    try {
      return decodeURIComponent(run)
    } catch {
      return run
    }
  })
}

export function describeDockerError(raw?: string | null): DockerErrorInfo {
  if (!raw) return { kind: 'unknown', decoded: '' }
  const decoded = decodeDockerError(raw)
  const lower = decoded.toLowerCase()
  if (lower.includes('deadline exceeded') || lower.includes('timed out')) {
    return { kind: 'timeout', decoded }
  }
  if (
    lower.includes('no such file') ||
    lower.includes('connection refused') ||
    lower.includes('cannot connect') ||
    lower.includes('daemon running')
  ) {
    return { kind: 'notRunning', decoded }
  }
  return { kind: 'other', decoded }
}

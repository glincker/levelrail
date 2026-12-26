export type SSHFailureKind =
  'sudo' | 'unreachable' | 'hostKey' | 'auth' | 'docker' | 'other'

// Order matters: a host key mismatch arrives wrapped in "authenticate to", and
// an unreadable host key is really a connection problem.
const PATTERNS: [Exclude<SSHFailureKind, 'other'>, RegExp][] = [
  ['sudo', /passwordless sudo|sudo password|not in the sudoers/i],
  [
    'unreachable',
    /: dial |connection refused|refused the connection|did not answer|not reachable|could not be resolved|no route to host|timeout|timed out|could not read an ssh host key/i,
  ],
  ['hostKey', /host key/i],
  ['auth', /authenticate|no supported methods|permission denied \(publickey/i],
  ['docker', /docker/i],
]

export function classifySSHFailure(message: string): SSHFailureKind {
  return PATTERNS.find(([, pattern]) => pattern.test(message))?.[0] ?? 'other'
}

// ref: 0023a94a426e

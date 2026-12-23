// Turns an SSH node provision failure into plain words plus one command the
// operator can run to check or fix it. Unknown reasons return undefined.
export type SSHFailureKind =
  | 'auth'
  | 'unreachable'
  | 'hostKey'
  | 'os'
  | 'arch'
  | 'systemd'
  | 'docker'
  | 'sudo'
  | 'enrollTimeout'

export interface SSHTarget {
  host: string
  user: string
  port: string
}

export interface SSHFailureHint {
  kind: SSHFailureKind
  command?: string
}

const RULES: ReadonlyArray<[SSHFailureKind, RegExp]> = [
  ['hostKey', /host key|knownhosts|key mismatch/i],
  [
    'auth',
    /authenticate|unable to auth|permission denied \(publickey|no supported methods|parse private key/i,
  ],
  [
    'unreachable',
    /dial |connection refused|no route to host|i\/o timeout|network is unreachable|connection timed out/i,
  ],
  ['sudo', /sudo|a password is required|not in the sudoers/i],
  ['os', /unsupported OS/i],
  ['arch', /unsupported CPU architecture/i],
  ['systemd', /no systemd/i],
  ['docker', /install Docker|start Docker/i],
  ['enrollTimeout', /timed out waiting for the node to enroll/i],
]

function sshArgs(t: SSHTarget): string {
  const port = t.port && t.port !== '22' ? ` -p ${t.port}` : ''
  return `${t.user}@${t.host}${port}`
}

export function sshFailureHint(
  reason: string | undefined,
  target?: SSHTarget,
): SSHFailureHint | undefined {
  if (!reason) return undefined
  const kind = RULES.find(([, re]) => re.test(reason))?.[0]
  if (!kind) return undefined
  const at = target?.host && target.user ? sshArgs(target) : undefined
  switch (kind) {
    case 'auth':
      return {
        kind,
        command: at ? `ssh -o BatchMode=yes ${at} true` : undefined,
      }
    case 'unreachable':
      return {
        kind,
        command: target?.host
          ? `nc -vz ${target.host} ${target.port || '22'}`
          : undefined,
      }
    case 'sudo':
      return { kind, command: at ? `ssh ${at} sudo -n true` : undefined }
    case 'systemd':
      return { kind, command: at ? `ssh ${at} systemctl --version` : undefined }
    case 'docker':
      return {
        kind,
        command: at
          ? `ssh ${at} 'sudo journalctl -u docker -n 50 --no-pager'`
          : undefined,
      }
    case 'arch':
    case 'os':
      return { kind, command: at ? `ssh ${at} 'uname -sm'` : undefined }
    default:
      return { kind }
  }
}

// ref: 990df6c2f405

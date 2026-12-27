export type BackupErrorHint =
  'credentials' | 'bucket' | 'denied' | 'disk' | 'unreachable'

// Signatures are storage-side on purpose: a database engine's own "access denied"
// or "connection refused" during a restore must not blame the backup target.
const SIGNATURES: [BackupErrorHint, RegExp][] = [
  [
    'credentials',
    /InvalidAccessKeyId|SignatureDoesNotMatch|AuthenticationFailed|ssh: unable to authenticate/,
  ],
  ['bucket', /NoSuchBucket|ContainerNotFound/],
  [
    'denied',
    /\bAccessDenied\b|AuthorizationFailure|AuthorizationPermissionMismatch|api error Forbidden|StatusCode: 403\b/,
  ],
  [
    'disk',
    /no space left on device|disk quota exceeded|local backup skipped, only/i,
  ],
  [
    'unreachable',
    /dial (tcp|udp)\b|no such host|request send failed|TLS handshake timeout/i,
  ],
]

export function backupErrorHint(error: string): BackupErrorHint | null {
  return SIGNATURES.find(([, pattern]) => pattern.test(error))?.[0] ?? null
}

// ref: e5056cb39a5d

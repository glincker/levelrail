export type AcmeFailureKey =
  | 'caa'
  | 'rate_limit'
  | 'dns_permission'
  | 'dns'
  | 'no_response'
  | 'unauthorized'
  | 'unknown'

// A refused DNS-01 record also says "unauthorized", which would blame port 80.
const DNS_CHALLENGE = ['dns-01', '_acme-challenge', 'txt record']
const REFUSED = [
  '401',
  '403',
  'unauthorized',
  'forbidden',
  'authentication',
  'permission',
  'accessdenied',
  'access denied',
  'invalid api token',
  'not authorized',
]

// First match wins: CAA and rate limits are checked before the broader
// connection and DNS wording they can share with other failures.
const RULES: ReadonlyArray<readonly [AcmeFailureKey, readonly string[]]> = [
  ['caa', ['caa record', 'caa forbid', 'urn:ietf:params:acme:error:caa']],
  [
    'rate_limit',
    [
      'ratelimited',
      'rate limit',
      'too many certificates',
      'too many failed',
      'too many new orders',
    ],
  ],
  [
    'dns',
    [
      'nxdomain',
      'no valid a ',
      'no valid aaaa',
      'no valid ip addresses',
      'dns problem',
      'no such host',
      'could not resolve',
      'dns name does not exist',
    ],
  ],
  [
    'no_response',
    [
      'no_response',
      'timeout during connect',
      'connection timed out',
      'i/o timeout',
      'connection refused',
      'firewall',
    ],
  ],
  [
    'unauthorized',
    ['unauthorized', 'invalid response from', 'invalid_response'],
  ],
]

/** Classifies a raw ACME error into a stable key for plain-language copy. */
export function acmeFailureKey(raw: string | undefined): AcmeFailureKey {
  const text = (raw ?? '').toLowerCase()
  if (!text) return 'unknown'
  const has = (needles: readonly string[]) =>
    needles.some((n) => text.includes(n))
  for (const [key, needles] of RULES) {
    if (key === 'dns' && has(DNS_CHALLENGE) && has(REFUSED)) {
      return 'dns_permission'
    }
    if (has(needles)) return key
  }
  return 'unknown'
}

const RETRY_AFTER =
  /retry after\s+(\d{4}-\d{2}-\d{2}(?:[ T]\d{2}:\d{2}:\d{2})?(?:\s?UTC|Z)?)/i

/** The "retry after" time a rate limit error carries, if any. */
export function acmeRetryAfter(raw: string | undefined): string | undefined {
  const m = RETRY_AFTER.exec(raw ?? '')
  return m?.[1]?.trim() || undefined
}

// ref: 560d42063c1e

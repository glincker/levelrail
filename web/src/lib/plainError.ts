// Maps raw error chains to a plain-words key; order matters, specific causes first.
const CAUSES = [
  ['nameTaken', /name [^\n]*is already in use|already in use by container/i],
  [
    'portTaken',
    /port is already allocated|address already in use|in use by another process|eaddrinuse/i,
  ],
  ['disk', /no space left|disk (is )?full/i],
  ['memory', /out of memory|oom[- ]?kill|cannot allocate memory/i],
  ['image', /no such image|manifest unknown|pull access denied|pull image/i],
  ['permission', /permission denied|unauthorized|forbidden/i],
  ['refused', /connection refused|no route to host|no such host/i],
  ['timeout', /time[d ]?out|deadline exceeded/i],
  ['exit', /exit(ed)? (status|code|with)/i],
] as const

export type ErrorCause = (typeof CAUSES)[number][0]

const MAX_PLAIN = 90

export function errorCause(detail: string): ErrorCause | null {
  return CAUSES.find(([, re]) => re.test(detail))?.[0] ?? null
}

/** The innermost part of a wrapped "a: b: c" chain, short enough for a list row. */
export function shortError(detail: string): string {
  const line = detail.trim().split('\n')[0] ?? ''
  const parts = line.split(': ')
  const last = parts.length > 2 ? (parts[parts.length - 1] ?? line) : line
  return last.length > MAX_PLAIN ? `${last.slice(0, MAX_PLAIN)}...` : last
}

// ref: 05a05aefe6ee

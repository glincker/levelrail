/** 1-based, inclusive line numbers of the whole deploy log. */
export interface LineRange {
  start: number
  end: number
}

const LINE_HASH = /^#L(\d+)(?:-L?(\d+))?$/

export function parseLineHash(hash: string): LineRange | null {
  const m = LINE_HASH.exec(hash)
  if (!m?.[1]) return null
  const a = Number(m[1])
  const b = m[2] ? Number(m[2]) : a
  if (a < 1 || b < 1) return null
  return { start: Math.min(a, b), end: Math.max(a, b) }
}

export function formatLineHash({ start, end }: LineRange): string {
  return start === end ? `#L${start}` : `#L${start}-L${end}`
}

export function deployLogLineURL(
  appName: string,
  deployId: string,
  range: LineRange,
): string {
  const path = `/apps/${encodeURIComponent(appName)}/deploys/${encodeURIComponent(deployId)}/logs`
  return `${window.location.origin}${path}${formatLineHash(range)}`
}

// ref: 1f32463a8bab

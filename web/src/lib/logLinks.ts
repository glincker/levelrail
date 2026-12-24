export interface LogLinkRange {
  start: number
  end: number
  href: string
}

const URL_RE = /\bhttps?:\/\/[^\s"'<>`\\]+/gi
const TRAILING = new Set(['.', ',', ';', ':', '!', '?', ')', ']', '}'])
const OPENERS: Record<string, string> = { ')': '(', ']': '[', '}': '{' }

// Sentence punctuation is not part of the address; a closing bracket stays when the URL opened it.
function trimUrl(raw: string): string {
  let url = raw
  while (url.length > 0) {
    const last = url.slice(-1)
    if (!TRAILING.has(last)) break
    const open = OPENERS[last]
    if (open && url.split(open).length >= url.split(last).length) break
    url = url.slice(0, -1)
  }
  return url
}

// Log text is untrusted: only http(s) without embedded credentials becomes a link.
function safeHref(text: string): string | null {
  try {
    const u = new URL(text)
    if (u.protocol !== 'http:' && u.protocol !== 'https:') return null
    if (u.username || u.password) return null
    return u.href
  } catch {
    return null
  }
}

/** Character ranges of the web addresses in one plain log line. */
export function findLogLinks(text: string): LogLinkRange[] {
  const out: LogLinkRange[] = []
  for (const m of text.matchAll(URL_RE)) {
    const url = trimUrl(m[0])
    const href = safeHref(url)
    if (href) {
      out.push({ start: m.index, end: m.index + url.length, href })
    }
  }
  return out
}

/** Regroups styled pieces so each address, however many pieces it spans, is one group. */
export function groupByLinks<T extends { text: string }>(
  pieces: readonly T[],
): { href: string | null; pieces: T[] }[] {
  const links = findLogLinks(pieces.map((p) => p.text).join(''))
  if (links.length === 0) return [{ href: null, pieces: [...pieces] }]
  const groups: { href: string | null; pieces: T[] }[] = []
  let offset = 0
  let li = 0
  let currentLink: LogLinkRange | null = null
  for (const piece of pieces) {
    let from = 0
    while (from < piece.text.length) {
      const at = offset + from
      while (li < links.length && (links[li]?.end ?? 0) <= at) li++
      const next = links[li]
      const link = next && next.start <= at ? next : null
      const stop = link ? link.end : (next?.start ?? Infinity)
      const to = Math.min(piece.text.length, stop - offset)
      const part = { ...piece, text: piece.text.slice(from, to) }
      const last = groups[groups.length - 1]
      if (last && link === currentLink) last.pieces.push(part)
      else groups.push({ href: link?.href ?? null, pieces: [part] })
      currentLink = link
      from = to
    }
    offset += piece.text.length
  }
  return groups
}

// Client-side shape checks so a typo is caught before the request; the server stays the judge.

// Cloudflare's own TXT content limit.
export const TXT_MAX = 2048
const PROXIABLE = new Set(['A', 'AAAA', 'CNAME'])

export const isProxiable = (type: string) => PROXIABLE.has(type)

export function isIPv4(v: string): boolean {
  const parts = v.split('.')
  return (
    parts.length === 4 &&
    parts.every((p) => /^\d{1,3}$/.test(p) && Number(p) <= 255)
  )
}

export function isIPv6(v: string): boolean {
  if (!/^[0-9a-f:.]+$/i.test(v) || !v.includes(':')) return false
  const halves = v.split('::')
  if (halves.length > 2) return false
  const groups = (s: string) => (s === '' ? [] : s.split(':'))
  const all = halves.flatMap(groups)
  if (all.includes('')) return false
  const tail = all[all.length - 1] ?? ''
  const v4 = tail.includes('.')
  if (v4 && !isIPv4(tail)) return false
  const count = all.length + (v4 ? 1 : 0)
  if (
    !all
      .filter((g, i) => !(v4 && i === all.length - 1) && g !== '')
      .every((g) => /^[0-9a-f]{1,4}$/i.test(g))
  ) {
    return false
  }
  return halves.length === 2 ? count < 8 : count === 8
}

export function isHostname(v: string): boolean {
  const h = v.replace(/\.$/, '')
  if (h === '' || h.length > 253) return false
  return h
    .split('.')
    .every((l) => /^(\*|[a-z0-9_]([a-z0-9_-]{0,61}[a-z0-9_])?)$/i.test(l))
}

export type DnsFieldError =
  'name' | 'ipv4' | 'ipv6' | 'host' | 'txtLong' | 'required' | 'priority'

export interface DnsDraft {
  type: string
  name: string
  content: string
  priority: string
}

// Returns the first failing field and a message key, or null when it looks valid.
export function validateDraft(
  d: DnsDraft,
): { field: 'name' | 'content' | 'priority'; error: DnsFieldError } | null {
  const name = d.name.trim()
  const content = d.content.trim()
  if (name !== '@' && !isHostname(name)) return { field: 'name', error: 'name' }
  if (content === '') return { field: 'content', error: 'required' }
  switch (d.type) {
    case 'A':
      if (!isIPv4(content)) return { field: 'content', error: 'ipv4' }
      break
    case 'AAAA':
      if (!isIPv6(content)) return { field: 'content', error: 'ipv6' }
      break
    case 'CNAME':
    case 'NS':
    case 'MX':
      if (!isHostname(content)) return { field: 'content', error: 'host' }
      break
    case 'TXT':
      if (content.length > TXT_MAX)
        return { field: 'content', error: 'txtLong' }
      break
  }
  if (d.type === 'MX' || d.type === 'SRV') {
    if (!/^\d{1,5}$/.test(d.priority.trim())) {
      return { field: 'priority', error: 'priority' }
    }
  }
  return null
}

// ref: 21a44cd922cc

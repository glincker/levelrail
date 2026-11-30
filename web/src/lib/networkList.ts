// Client-side check of a token's allowed networks. The server (netip) is the real gate;
// this only catches typos before the request, so it mirrors netip's strictness.

const num = (raw: unknown, fallback: number): number => {
  const n = Number(raw)
  return Number.isFinite(n) && n > 0 ? n : fallback
}

// Same cap the server enforces on one allowlist; env only seeds the default.
export const TOKEN_NETWORKS_MAX = num(
  import.meta.env.VITE_TOKEN_NETWORKS_MAX,
  100,
)

function isIPv4(s: string): boolean {
  const parts = s.split('.')
  return (
    parts.length === 4 &&
    parts.every(
      (p) =>
        /^\d{1,3}$/.test(p) &&
        Number(p) <= 255 &&
        (p === '0' || !p.startsWith('0')),
    )
  )
}

function isIPv6(raw: string): boolean {
  if (!raw.includes(':') || raw.includes(':::') || raw.includes('%'))
    return false
  let s = raw
  const last = s.lastIndexOf(':')
  const tail = s.slice(last + 1)
  if (tail.includes('.')) {
    if (!isIPv4(tail)) return false
    s = `${s.slice(0, last + 1)}0:0`
  }
  const halves = s.split('::')
  if (halves.length > 2) return false
  const groups = halves.flatMap((h) => (h === '' ? [] : h.split(':')))
  if (!groups.every((g) => /^[0-9a-fA-F]{1,4}$/.test(g))) return false
  return halves.length === 2 ? groups.length <= 7 : groups.length === 8
}

function isAddress(s: string): boolean {
  return isIPv4(s) || isIPv6(s)
}

export function isValidNetwork(entry: string): boolean {
  const [addr = '', bits, ...rest] = entry.split('/')
  if (rest.length > 0) return false
  if (bits === undefined) return isAddress(addr)
  if (!/^\d{1,3}$/.test(bits) || (bits.length > 1 && bits.startsWith('0')))
    return false
  const max = isIPv4(addr) ? 32 : isIPv6(addr) ? 128 : -1
  return max >= 0 && Number(bits) <= max
}

export interface ParsedNetworks {
  entries: string[]
  invalid: string[]
  tooMany: boolean
}

// Commas, spaces and new lines all separate entries; duplicates collapse.
export function parseNetworkInput(raw: string): ParsedNetworks {
  const entries = [...new Set(raw.split(/[\s,]+/).filter((e) => e.length > 0))]
  return {
    entries,
    invalid: entries.filter((e) => !isValidNetwork(e)),
    tooMany: entries.length > TOKEN_NETWORKS_MAX,
  }
}

/** Private ranges offered as one tap presets. */
export const PRIVATE_NETWORKS = [
  '10.0.0.0/8',
  '172.16.0.0/12',
  '192.168.0.0/16',
  'fc00::/7',
] as const

export interface Network {
  bytes: number[]
  prefix: number
}

function parseV4(text: string): number[] | null {
  const parts = text.split('.')
  if (parts.length !== 4) return null
  const bytes = parts.map((p) =>
    /^(?:0|[1-9]\d{0,2})$/.test(p) ? Number(p) : 256,
  )
  return bytes.every((b) => b < 256) ? bytes : null
}

function groupsOf(half: string): number[] | null {
  if (half === '') return []
  const out: number[] = []
  const parts = half.split(':')
  for (const [i, part] of parts.entries()) {
    if (part.includes('.') && i === parts.length - 1) {
      const v4 = parseV4(part)
      if (!v4) return null
      out.push(...v4)
    } else if (/^[\da-f]{1,4}$/i.test(part)) {
      const n = Number.parseInt(part, 16)
      out.push(n >> 8, n & 255)
    } else {
      return null
    }
  }
  return out
}

function parseV6(text: string): number[] | null {
  const halves = text.split('::')
  if (halves.length > 2) return null
  const head = groupsOf(halves[0] ?? '')
  const tail = halves.length === 2 ? groupsOf(halves[1] ?? '') : []
  if (!head || !tail) return null
  const gap = 16 - head.length - tail.length
  if (halves.length === 1 ? gap !== 0 : gap < 2) return null
  return [...head, ...Array.from({ length: gap }, () => 0), ...tail]
}

function parseAddress(text: string): number[] | null {
  const bytes = text.includes(':') ? parseV6(text) : parseV4(text)
  // ::ffff:1.2.3.4 is the IPv4 address, as the server treats it.
  const mapped =
    bytes?.length === 16 &&
    bytes.slice(0, 10).every((b) => b === 0) &&
    bytes[10] === 255 &&
    bytes[11] === 255
  return mapped ? bytes.slice(12) : bytes
}

/** One address or CIDR block; null when it is neither. */
export function parseNetwork(text: string): Network | null {
  const [address = '', size, ...rest] = text.trim().split('/')
  const bytes = parseAddress(address)
  if (!bytes || rest.length > 0) return null
  const bits = bytes.length * 8
  if (size === undefined) return { bytes, prefix: bits }
  if (!/^\d{1,3}$/.test(size) || Number(size) > bits) return null
  return { bytes, prefix: Number(size) }
}

function contains(net: Network, address: number[]): boolean {
  if (net.bytes.length !== address.length) return false
  return net.bytes.every((byte, i) => {
    const bits = Math.min(8, Math.max(0, net.prefix - i * 8))
    const mask = (0xff << (8 - bits)) & 0xff
    return (byte & mask) === ((address[i] ?? 0) & mask)
  })
}

/** Whether the allowlist lets this address in. An empty list allows all, and an unreadable address is left to the server. */
export function addressCovered(address: string, networks: string[]): boolean {
  const own = parseNetwork(address)
  if (networks.length === 0 || !own) return true
  return networks.some((n) => {
    const net = parseNetwork(n)
    return net !== null && contains(net, own.bytes)
  })
}

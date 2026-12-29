const MAX_TRIES = 9

const normalize = (name: string) => name.trim().toLowerCase().replace(/\.$/, '')

// firstFreeHost returns the first of label, label-2, ... under zone that nothing uses.
export function firstFreeHost(
  label: string,
  zone: string,
  taken: readonly string[],
): string | null {
  const base =
    normalize(label)
      .replace(/[^a-z0-9-]+/g, '-')
      .replace(/^-+|-+$/g, '')
      .slice(0, 60) || 'app'
  const root = normalize(zone)
  // Record names may be relative to the zone or fully qualified.
  const used = new Set(taken.map(normalize))
  for (let n = 1; n <= MAX_TRIES; n++) {
    const sub = n === 1 ? base : `${base}-${String(n)}`
    const host = `${sub}.${root}`
    if (!used.has(host) && !used.has(sub)) return host
  }
  return null
}

// ref: 1fe34755d0d2

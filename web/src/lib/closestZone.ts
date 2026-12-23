// Finds the connected DNS zone a mistyped domain most likely meant.

const lastTwo = (name: string) => name.split('.').slice(-2).join('.')

export function inZones(domain: string, zones: readonly string[]): boolean {
  const d = domain.toLowerCase()
  return zones.some((z) => d === z || d.endsWith(`.${z}`))
}

function distance(a: string, b: string): number {
  let prev = Array.from({ length: b.length + 1 }, (_, i) => i)
  for (let i = 1; i <= a.length; i++) {
    const next = [i]
    for (let j = 1; j <= b.length; j++) {
      const swap = a[i - 1] === b[j - 1] ? 0 : 1
      next[j] = Math.min(
        (prev[j] ?? 0) + 1,
        (next[j - 1] ?? 0) + 1,
        (prev[j - 1] ?? 0) + swap,
      )
    }
    prev = next
  }
  return prev[b.length] ?? 0
}

/** The same host name moved to the nearest zone, or null when there is nothing to suggest. */
export function suggestInZone(
  domain: string,
  zones: readonly string[],
): { zone: string; domain: string } | null {
  const d = domain.toLowerCase()
  if (zones.length === 0 || inZones(d, zones)) return null
  const base = lastTwo(d)
  const zone = [...zones].sort(
    (a, b) => distance(base, a) - distance(base, b),
  )[0]
  if (!zone) return null
  const sub = d.split('.').slice(0, -2).join('.')
  return { zone, domain: sub ? `${sub}.${zone}` : zone }
}

// ref: 39cc199da871

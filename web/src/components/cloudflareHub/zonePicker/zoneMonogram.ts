// Deterministic tint per domain so a zone keeps its colour across renders.
const TINTS = [
  'bg-tone-info-soft text-tone-info-fg',
  'bg-tone-success-soft text-tone-success-fg',
  'bg-tone-warning-soft text-tone-warning-fg',
  'bg-tone-danger-soft text-tone-danger-fg',
  'bg-tone-accent-soft text-tone-accent-fg',
  'bg-tone-neutral-soft text-tone-neutral-fg',
] as const

export function domainHash(name: string): number {
  let h = 5381
  for (let i = 0; i < name.length; i++) h = (h * 33 + name.charCodeAt(i)) >>> 0
  return h
}

export function monogramLetter(name: string): string {
  return (name.trim().charAt(0) || '?').toUpperCase()
}

export function monogramTint(name: string): string {
  return TINTS[domainHash(name) % TINTS.length] ?? TINTS[0]
}

export function faviconUrl(zoneId: string, bust = 0): string {
  const base = `/api/v1/cloudflare/zones/${encodeURIComponent(zoneId)}/favicon`
  return bust ? `${base}?r=${bust}` : base
}

// ref: 5c1e7a90b3d2

// ref: e9f6ccd09d93

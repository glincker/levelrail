const DAY_MS = 86_400_000

/** Whole days until the certificate expires, negative once it has. */
export function daysLeft(notAfter: string, now = Date.now()): number {
  return Math.floor((Date.parse(notAfter) - now) / DAY_MS)
}

export function formatDay(iso: string, locale: string): string {
  return new Date(iso).toLocaleDateString(locale, { dateStyle: 'medium' })
}

// ref: 0b247607e750

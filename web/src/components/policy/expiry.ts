export const DAY_MS = 86_400_000

export const dayOf = (d: Date) =>
  `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`

// The chosen day at the current time, so a 90 day pick is never over 90 days.
export function expiryOf(day: string, now = new Date()): string {
  const [y = 0, m = 1, d = 1] = day.split('-').map(Number)
  const at = new Date(now)
  at.setFullYear(y, m - 1, d)
  return at.toISOString()
}

// ref: c68bf93e2ec4

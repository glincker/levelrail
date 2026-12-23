export type DayPart = 'morning' | 'afternoon' | 'evening' | 'late'

export function dayPart(date: Date): DayPart {
  const hour = date.getHours()
  if (hour >= 5 && hour < 12) return 'morning'
  if (hour >= 12 && hour < 17) return 'afternoon'
  if (hour >= 17 && hour < 22) return 'evening'
  return 'late'
}

export function greetingName(displayName: string, username: string): string {
  return displayName.trim() || (username.split('@')[0] ?? username)
}

export function deploysSince(
  attempts: ReadonlyArray<{ started_at: string } | undefined>,
  now: number,
): number {
  const midnight = new Date(now).setHours(0, 0, 0, 0)
  return attempts.filter((a) => a && Date.parse(a.started_at) >= midnight)
    .length
}

// ref: 7d62d3757182

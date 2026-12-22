export type DayPart = 'morning' | 'afternoon' | 'evening' | 'late'
export type Weather = 'clear' | 'cloudy' | 'stormy'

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

// Null means not enough is known yet, so no weather is claimed.
export function fleetWeather(input: {
  failing?: number
  level: 'ok' | 'warning' | 'critical'
  complete: boolean
  problems: number
}): Weather | null {
  if ((input.failing ?? 0) > 0 || input.level === 'critical') return 'stormy'
  if (input.level === 'warning' || input.problems > 0) return 'cloudy'
  if (input.failing === undefined || !input.complete) return null
  return 'clear'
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

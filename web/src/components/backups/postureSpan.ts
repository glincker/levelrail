export function span(seconds: number | undefined): string | null {
  if (seconds === undefined) return null
  if (seconds < 90) return `${seconds}s`
  if (seconds < 5400) return `${Math.round(seconds / 60)}m`
  if (seconds < 172800) return `${Math.round(seconds / 3600)}h`
  return `${Math.round(seconds / 86400)}d`
}

// ref: 6b6d0d3813d8

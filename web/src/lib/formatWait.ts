// Lockouts run to many minutes, so raw seconds are unreadable.
export function formatWait(totalSeconds: number): string {
  if (totalSeconds < 60) return `${totalSeconds}s`
  const minutes = Math.floor(totalSeconds / 60)
  const seconds = totalSeconds % 60
  return seconds === 0 ? `${minutes} min` : `${minutes} min ${seconds}s`
}

// ref: eca715198cb5

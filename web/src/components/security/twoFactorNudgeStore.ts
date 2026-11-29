// Per-user "remind me later" timestamp, kept in localStorage like the other dismissible prompts.

const KEY_PREFIX = 'dashboard-2fa-nudge-until:'

// Matches the "Remind me in 1 day" button text.
export const REMIND_MS = 24 * 3_600_000

function keyFor(username: string): string {
  return `${KEY_PREFIX}${username}`
}

export function readRemindUntil(username: string): number {
  try {
    const raw = window.localStorage.getItem(keyFor(username))
    const value = raw === null ? 0 : Number(raw)
    return Number.isFinite(value) ? value : 0
  } catch {
    return 0
  }
}

export function writeRemindUntil(username: string, now = Date.now()): number {
  const until = now + REMIND_MS
  try {
    window.localStorage.setItem(keyFor(username), String(until))
  } catch {
    // A blocked store only means the nudge returns next session.
  }
  return until
}

// Tunables for the account recovery nudge; the build environment can override the default.
function envInt(raw: unknown, fallback: number): number {
  const n = typeof raw === 'string' ? Number.parseInt(raw, 10) : NaN
  return Number.isFinite(n) && n > 0 ? n : fallback
}

const env = import.meta.env as Record<string, unknown>

/** Days the at risk banner stays hidden after it is dismissed. */
export const RECOVERY_NUDGE_SNOOZE_DAYS = envInt(
  env.VITE_RECOVERY_NUDGE_SNOOZE_DAYS,
  7,
)

export const RECOVERY_NUDGE_KEY = 'levelrail.recovery.nudge.snoozedUntil.v1'
const DAY_MS = 86_400_000

export function isNudgeSnoozed(now = Date.now()): boolean {
  try {
    const until = Number(window.localStorage.getItem(RECOVERY_NUDGE_KEY))
    return Number.isFinite(until) && until > now
  } catch {
    return false
  }
}

export function snoozeNudge(now = Date.now()): void {
  try {
    window.localStorage.setItem(
      RECOVERY_NUDGE_KEY,
      String(now + RECOVERY_NUDGE_SNOOZE_DAYS * DAY_MS),
    )
  } catch {
    // Storage blocked: the banner stays hidden for this view only.
  }
}

// ref: d4b34ab2635a

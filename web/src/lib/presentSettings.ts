const KEY = 'dashboard.present.v1'

export const PRESENT_INTERVAL_CHOICES = [10, 20, 30, 60, 120]
export const PRESENT_DEFAULT_SECONDS = Number(
  import.meta.env.VITE_PRESENT_INTERVAL_SECONDS || 30,
)

export interface PresentSettings {
  seconds: number
  /** Tabs left out, so a board created later is shown by default. */
  skipped: string[]
}

export function loadPresentSettings(): PresentSettings {
  const fallback = { seconds: PRESENT_DEFAULT_SECONDS, skipped: [] }
  try {
    const raw: unknown = JSON.parse(window.localStorage.getItem(KEY) ?? 'null')
    if (!raw || typeof raw !== 'object') return fallback
    const { seconds, skipped } = raw as Partial<PresentSettings>
    return {
      seconds: PRESENT_INTERVAL_CHOICES.includes(Number(seconds))
        ? Number(seconds)
        : PRESENT_DEFAULT_SECONDS,
      skipped: Array.isArray(skipped)
        ? skipped.filter((id) => typeof id === 'string')
        : [],
    }
  } catch {
    return fallback
  }
}

export function storePresentSettings(next: PresentSettings) {
  try {
    window.localStorage.setItem(KEY, JSON.stringify(next))
  } catch {
    // Storage can be blocked; the choice then lasts for this visit only.
  }
}

// ref: 2bf7d19b0cae

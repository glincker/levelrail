// When this browser last showed the home page, to mark newer deploys.
export const LAST_HOME_VISIT_KEY = 'levelrail.home.lastVisit'

export function readLastHomeVisit(): number | null {
  try {
    const n = Number(window.localStorage.getItem(LAST_HOME_VISIT_KEY))
    return n > 0 ? n : null
  } catch {
    return null
  }
}

export function writeLastHomeVisit(at: number = Date.now()): void {
  try {
    window.localStorage.setItem(LAST_HOME_VISIT_KEY, String(at))
  } catch {
    // Storage unavailable: nothing is marked as new.
  }
}

// ref: 6d748b3f6ce7

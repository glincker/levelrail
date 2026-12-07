import { useState } from 'react'
import { SLEEP_SUGGESTION_ID } from './suggestions'

const sessionKey = (app: string) => `overview.dismissed.${app}`
const keptKey = (app: string) => `overview.dismissed.kept.${app}`

// A declined offer stays declined; a hidden signal returns next session.
const KEPT_IDS: ReadonlySet<string> = new Set([SLEEP_SUGGESTION_ID])

function read(store: () => Storage, key: string): string[] {
  try {
    const raw = store().getItem(key)
    return raw ? (JSON.parse(raw) as string[]) : []
  } catch {
    return []
  }
}

/** Suggestion ids the user dismissed: offers per browser, the rest per session. */
export function useDismissed(app: string) {
  const [dismissed, setDismissed] = useState(
    () =>
      new Set([
        ...read(() => sessionStorage, sessionKey(app)),
        ...read(() => localStorage, keptKey(app)),
      ]),
  )
  const dismiss = (id: string) => {
    const next = new Set(dismissed).add(id)
    setDismissed(next)
    try {
      const ids = [...next]
      sessionStorage.setItem(
        sessionKey(app),
        JSON.stringify(ids.filter((v) => !KEPT_IDS.has(v))),
      )
      localStorage.setItem(
        keptKey(app),
        JSON.stringify(ids.filter((v) => KEPT_IDS.has(v))),
      )
    } catch {
      // storage unavailable: dismissal lasts for this render tree only
    }
  }
  return { dismissed, dismiss }
}

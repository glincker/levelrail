import { useState } from 'react'

const sessionKey = (app: string) => `overview.dismissed.${app}`

function read(key: string): string[] {
  try {
    const raw = sessionStorage.getItem(key)
    return raw ? (JSON.parse(raw) as string[]) : []
  } catch {
    return []
  }
}

/** Suggestion ids the user dismissed for this session. */
export function useDismissed(app: string) {
  const [dismissed, setDismissed] = useState(
    () => new Set(read(sessionKey(app))),
  )
  const dismiss = (id: string) => {
    const next = new Set(dismissed).add(id)
    setDismissed(next)
    try {
      sessionStorage.setItem(sessionKey(app), JSON.stringify([...next]))
    } catch {
      // storage unavailable: dismissal lasts for this render tree only
    }
  }
  return { dismissed, dismiss }
}

// Kept for this tab only: a command line can carry a password.
const HISTORY_SIZE = 6

const key = (app: string) => `exec-history:${app}`

export function readExecHistory(app: string): string[] {
  try {
    const value: unknown = JSON.parse(sessionStorage.getItem(key(app)) ?? '[]')
    return Array.isArray(value)
      ? value.filter((x): x is string => typeof x === 'string')
      : []
  } catch {
    return []
  }
}

export function pushExecHistory(app: string, line: string): string[] {
  const next = [line, ...readExecHistory(app).filter((x) => x !== line)].slice(
    0,
    HISTORY_SIZE,
  )
  try {
    sessionStorage.setItem(key(app), JSON.stringify(next))
  } catch {
    // Storage may be blocked, the list still works until the page closes.
  }
  return next
}

// ref: a3b711203a95

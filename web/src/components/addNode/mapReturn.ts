import { createContext } from 'react'
import { safeReturnPath } from '@/lib/connectionState'

/** Set when the wizard was opened with a `return` path, so a map gets the user back. */
export const MapReturnContext = createContext<{
  /** Records the new server's id or name for the map to mark. */
  arrive: (server: string) => void
  /** Closes without going back, for actions that navigate elsewhere. */
  leave: () => void
} | null>(null)

export function readReturnPath(
  search = window.location.search,
): string | undefined {
  return safeReturnPath(new URLSearchParams(search).get('return'))
}

// Router params are JSON encoded, so decode them or they get quoted twice.
function decode(value: string): unknown {
  try {
    return JSON.parse(value) as unknown
  } catch {
    return value
  }
}

export function returnTarget(path: string, arriving?: string) {
  const url = new URL(path, window.location.origin)
  const search: Record<string, unknown> = {}
  url.searchParams.forEach((value, key) => {
    search[key] = decode(value)
  })
  delete search.arriving
  if (arriving) search.arriving = arriving
  return {
    to: url.pathname,
    search: search as never, // any route, so the params cannot be typed
    ...(url.hash ? { hash: url.hash.slice(1) } : {}),
  }
}

// ref: 86feff651775

import { useEffect, useState } from 'react'

/** True until the given time passes, then re-renders by itself. */
export function useBlockedUntil(until: number): boolean {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    if (!until) return undefined
    const wait = Math.min(Math.max(0, until - Date.now()), 2 ** 31 - 1)
    const id = window.setTimeout(() => {
      setNow(Date.now())
    }, wait)
    return () => {
      window.clearTimeout(id)
    }
  }, [until])
  return until > now
}

// ref: 75b30cf3fbf8

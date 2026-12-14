import { useEffect, useState } from 'react'
import { CF_SLOW_MS } from '../queries/cloudflareQueryOptions'

// True once `active` has held longer than the cap, so a stuck request can offer a retry.
export function useSlowAfter(
  active: boolean,
  ms: number = CF_SLOW_MS,
): boolean {
  const [slow, setSlow] = useState(false)
  useEffect(() => {
    if (!active) return
    const id = window.setTimeout(() => setSlow(true), ms)
    return () => {
      window.clearTimeout(id)
      setSlow(false)
    }
  }, [active, ms])
  return active && slow
}

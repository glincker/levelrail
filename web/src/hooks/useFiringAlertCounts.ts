import { useMemo } from 'react'
import { useInbox } from '../queries/inbox'

// Reuses the inbox query (and its poll interval); fired and unresolved rows count as firing.
export function useFiringAlertCounts(): ReadonlyMap<string, number> {
  const inbox = useInbox(false)
  const pages = inbox.data?.pages
  return useMemo(() => {
    const counts = new Map<string, number>()
    for (const item of pages?.flat() ?? []) {
      if (item.event !== 'fired' || item.resolved || !item.app) continue
      counts.set(item.app, (counts.get(item.app) ?? 0) + 1)
    }
    return counts
  }, [pages])
}

// ref: 14cdd45d5903

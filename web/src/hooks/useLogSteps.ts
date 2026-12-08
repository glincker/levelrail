import { useCallback, useMemo, useState } from 'react'
import type { LogLine } from './useLogStream'
import {
  groupLogSteps,
  stepOpenByDefault,
  type LogStepGroup,
} from '../lib/logSteps'

export type LogViewItem =
  | { kind: 'line'; key: string; line: LogLine }
  | {
      kind: 'step'
      key: string
      group: LogStepGroup
      open: boolean
      /** Matching lines while a filter is active. */
      hits?: number
    }

/** Flattens a log into virtualizer rows, with step headers that fold. */
export function useLogSteps({
  enabled,
  allLines,
  shownLines,
  filterKey,
  finished,
}: {
  enabled: boolean
  allLines: LogLine[]
  shownLines: LogLine[]
  /** Empty when no filter is active. */
  filterKey: string
  finished: boolean
}) {
  const groups = useMemo(
    () => (enabled ? groupLogSteps(allLines, finished) : []),
    [enabled, allLines, finished],
  )
  const [chosen, setChosen] = useState<ReadonlyMap<string, boolean>>(new Map())
  // A new filter starts with every matching step open again.
  const [closedHits, setClosedHits] = useState<{
    filter: string
    keys: ReadonlySet<string>
  }>({ filter: '', keys: new Set() })

  const items = useMemo<LogViewItem[]>(() => {
    const line = (l: LogLine): LogViewItem => ({
      kind: 'line',
      key: `l${l.id}`,
      line: l,
    })
    if (!enabled) return shownLines.map(line)
    const matches = filterKey ? new Set(shownLines.map((l) => l.id)) : null
    const out: LogViewItem[] = []
    for (const group of groups) {
      const own = matches
        ? group.lines.filter((l) => matches.has(l.id))
        : group.lines
      if (own.length === 0) continue
      let open = true
      if (group.label !== null) {
        open = matches
          ? closedHits.filter !== filterKey || !closedHits.keys.has(group.key)
          : (chosen.get(group.key) ?? stepOpenByDefault(group))
        out.push({
          kind: 'step',
          key: group.key,
          group,
          open,
          ...(matches ? { hits: own.length } : {}),
        })
      }
      if (open) for (const l of own) out.push(line(l))
    }
    return out
  }, [enabled, groups, shownLines, filterKey, chosen, closedHits])

  const toggle = useCallback(
    (key: string, open: boolean) => {
      if (!filterKey) {
        setChosen((prev) => new Map(prev).set(key, !open))
        return
      }
      setClosedHits((prev) => {
        const keys = new Set(prev.filter === filterKey ? prev.keys : [])
        if (open) keys.add(key)
        else keys.delete(key)
        return { filter: filterKey, keys }
      })
    },
    [filterKey],
  )

  const reveal = useCallback(
    (lineId: number) => {
      const group = groups.find((g) => g.lines.some((l) => l.id === lineId))
      if (!group) return
      setChosen((prev) => new Map(prev).set(group.key, true))
      setClosedHits({ filter: '', keys: new Set() })
    },
    [groups],
  )

  return { groups, items, toggle, reveal }
}

// ref: 8b6e064e0e45

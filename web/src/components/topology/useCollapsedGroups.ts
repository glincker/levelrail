import { useCallback, useState } from 'react'
import { parseCollapsedGroups } from '../../lib/infraCanvasLayout'

export const COLLAPSED_GROUPS_KEY = 'levelrail-canvas-groups-collapsed'

function readAll(): string | null {
  try {
    return localStorage.getItem(COLLAPSED_GROUPS_KEY)
  } catch {
    return null
  }
}

// Per user and browser: one key holds the collapsed group ids of every project.
export function useCollapsedGroups(projectId: string) {
  const [collapsed, setCollapsed] = useState<Set<string>>(() =>
    parseCollapsedGroups(readAll(), projectId),
  )
  const toggle = useCallback(
    (groupId: string) => {
      setCollapsed((prev) => {
        const next = new Set(prev)
        if (!next.delete(groupId)) next.add(groupId)
        try {
          const raw = readAll()
          const all: unknown = raw ? JSON.parse(raw) : {}
          const base =
            typeof all === 'object' && all !== null && !Array.isArray(all)
              ? all
              : {}
          localStorage.setItem(
            COLLAPSED_GROUPS_KEY,
            JSON.stringify({ ...base, [projectId]: [...next] }),
          )
        } catch {
          // Storage can be blocked; the fold still works for this visit.
        }
        return next
      })
    },
    [projectId],
  )
  return { collapsed, toggle }
}

// ref: 2cd76c736df5

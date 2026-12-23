import { useCallback, useState } from 'react'
import {
  parsePopped,
  poppedKey,
  stringifyPopped,
  togglePopped,
} from '../../lib/canvasSatellites'

function read(projectId: string): Set<string> {
  try {
    return parsePopped(localStorage.getItem(poppedKey(projectId)))
  } catch {
    return new Set()
  }
}

// Per browser: which domains the user popped out of their app card.
export function useCanvasPopped(projectId: string) {
  const [popped, setPopped] = useState(() => read(projectId))
  const toggle = useCallback(
    (id: string) =>
      setPopped((cur) => {
        const next = togglePopped(cur, id)
        try {
          localStorage.setItem(poppedKey(projectId), stringifyPopped(next))
        } catch {
          // Storage can be blocked; the choice still applies for this visit.
        }
        return next
      }),
    [projectId],
  )
  return { popped, toggle }
}

// ref: ea9255c56cb2

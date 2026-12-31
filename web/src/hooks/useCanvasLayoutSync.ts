import { useCallback, useEffect, useRef } from 'react'
import { useQuery } from '@tanstack/react-query'
import { ApiError } from '../lib/apiError'
import {
  createSaveBatcher,
  type LayoutPatch,
  type SaveBatcher,
} from '../lib/canvasLayoutSave'
import type { CanvasPositions, Point } from '../lib/infraCanvasLayout'
import {
  deleteCanvasLayout,
  fetchCanvasLayout,
  patchCanvasLayout,
} from '../queries/canvasLayout'

export type LayoutNotice = 'readOnly' | 'saveFailed'

export interface CanvasLayoutSync {
  // Undefined until the server answered or when the server is not usable.
  server: CanvasPositions | undefined
  queueMove: (id: string, to: Point) => void
  uploadLocal: (positions: CanvasPositions) => void
  reset: () => void
}

// Saves dragged positions per user. `enabled` is false on phone rows, whose
// auto rows must never overwrite the desktop layout. Local storage stays the
// offline cache, handled by the canvas hook.
export function useCanvasLayoutSync(
  projectId: string,
  enabled: boolean,
  onNotice: (kind: LayoutNotice) => void,
): CanvasLayoutSync {
  const q = useQuery({
    queryKey: ['canvasLayout', projectId],
    queryFn: ({ signal }) => fetchCanvasLayout(projectId, signal),
    enabled,
    staleTime: 60_000,
    retry: false,
  })
  const blocked = useRef(false)
  const noticed = useRef<Set<LayoutNotice>>(new Set())
  const notice = useRef(onNotice)
  useEffect(() => {
    notice.current = onNotice
  }, [onNotice])

  const say = useCallback((kind: LayoutNotice) => {
    if (noticed.current.has(kind)) return
    noticed.current.add(kind)
    notice.current(kind)
  }, [])

  const send = useCallback(
    (patch: LayoutPatch) => {
      if (blocked.current) return
      patchCanvasLayout(projectId, patch).catch((err: unknown) => {
        const status = err instanceof ApiError ? err.status : 0
        if (status === 403) {
          blocked.current = true
          say('readOnly')
        } else if (status === 400 || status === 413) {
          say('saveFailed')
        }
        // 404 and network errors: local cache keeps the layout.
      })
    },
    [projectId, say],
  )

  // Built in an effect so the pending save is sent, not lost, when the
  // project changes or the map closes.
  const batcher = useRef<SaveBatcher | null>(null)
  useEffect(() => {
    const b = createSaveBatcher(send)
    batcher.current = b
    return () => {
      b.flush()
      batcher.current = null
    }
  }, [send])

  const queueMove = useCallback(
    (id: string, to: Point) => {
      if (enabled) batcher.current?.add(id, to)
    },
    [enabled],
  )

  const uploadLocal = useCallback(
    (positions: CanvasPositions) => {
      if (enabled && Object.keys(positions).length > 0) send(positions)
    },
    [enabled, send],
  )

  const reset = useCallback(() => {
    batcher.current?.cancel()
    if (!enabled || blocked.current) return
    deleteCanvasLayout(projectId).catch((err: unknown) => {
      if (err instanceof ApiError && err.status === 403) {
        blocked.current = true
        say('readOnly')
      }
    })
  }, [enabled, projectId, say])

  return { server: enabled ? q.data : undefined, queueMove, uploadLocal, reset }
}

// ref: 3e495964b76a

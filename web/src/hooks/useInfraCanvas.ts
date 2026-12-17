import type { RefObject } from 'react'
import { useCallback, useEffect, useMemo, useState } from 'react'
import type { ProjectTopologyGraph } from '../types/projectTopology'
import {
  type CanvasPositions,
  type Point,
  type Viewport,
  clampScale,
  defaultPositions,
  fitViewport,
  mergePositions,
  parseSavedPositions,
  positionsStorageKey,
  visibleWorldRect,
  zoomAt,
} from '../lib/infraCanvasLayout'

function readSaved(projectId: string): CanvasPositions {
  try {
    return parseSavedPositions(
      window.localStorage.getItem(positionsStorageKey(projectId)),
    )
  } catch {
    return {}
  }
}

function writeSaved(projectId: string, positions: CanvasPositions) {
  try {
    window.localStorage.setItem(
      positionsStorageKey(projectId),
      JSON.stringify(positions),
    )
  } catch {
    // Private mode or quota: the layout just will not persist.
  }
}

// Owns pan/zoom, node positions and their per-project persistence. View
// changes are plain state applied as one CSS transform on the canvas
// layer, so panning never re-lays-out any node.
export function useInfraCanvas(
  projectId: string,
  graph: ProjectTopologyGraph,
  containerRef: RefObject<HTMLDivElement | null>,
  placements?: CanvasPositions,
) {
  const [size, setSize] = useState({ width: 0, height: 0 })
  const [view, setView] = useState<Viewport>({ x: 0, y: 0, scale: 1 })
  const [saved, setSaved] = useState<CanvasPositions>(() =>
    readSaved(projectId),
  )
  // Auto-fit follows the graph until the user pans, zooms or drags a node.
  const [touched, setTouched] = useState(false)
  const [fitInputs, setFitInputs] = useState<unknown[]>([])

  const positions = useMemo(
    () => mergePositions(graph, { ...placements, ...saved }),
    [graph, saved, placements],
  )

  useEffect(() => {
    const el = containerRef.current
    if (!el) return
    const measure = () =>
      setSize({ width: el.clientWidth, height: el.clientHeight })
    measure()
    const ro = new ResizeObserver(measure)
    ro.observe(el)
    return () => ro.disconnect()
  }, [containerRef])

  if (fitInputs[0] !== positions || fitInputs[1] !== size) {
    setFitInputs([positions, size])
    if (!touched && size.width > 0 && Object.keys(positions).length > 0) {
      setView(fitViewport(positions, size))
    }
  }

  useEffect(() => {
    const el = containerRef.current
    if (!el) return
    const onWheel = (e: WheelEvent) => {
      e.preventDefault()
      setTouched(true)
      const rect = el.getBoundingClientRect()
      if (e.ctrlKey || e.metaKey) {
        const anchor = { x: e.clientX - rect.left, y: e.clientY - rect.top }
        setView((v) => ({
          ...v,
          ...zoomAt(v, v.scale * Math.exp(-e.deltaY * 0.01), anchor),
        }))
      } else {
        setView((v) => ({ ...v, x: v.x - e.deltaX, y: v.y - e.deltaY }))
      }
    }
    el.addEventListener('wheel', onWheel, { passive: false })
    return () => el.removeEventListener('wheel', onWheel)
  }, [containerRef])

  const panBy = useCallback((dx: number, dy: number) => {
    setTouched(true)
    setView((v) => ({ ...v, x: v.x + dx, y: v.y + dy }))
  }, [])

  const zoomBy = useCallback(
    (factor: number) => {
      setTouched(true)
      setView((v) => ({
        ...v,
        ...zoomAt(v, clampScale(v.scale * factor), {
          x: size.width / 2,
          y: size.height / 2,
        }),
      }))
    },
    [size],
  )

  const zoomTo = useCallback(
    (scale: number) => {
      setTouched(true)
      setView((v) => ({
        ...v,
        ...zoomAt(v, scale, { x: size.width / 2, y: size.height / 2 }),
      }))
    },
    [size],
  )

  // Puts a world point (from the minimap) in the middle of the screen.
  const centerOn = useCallback(
    (p: Point) => {
      setTouched(true)
      setView((v) => ({
        ...v,
        x: size.width / 2 - p.x * v.scale,
        y: size.height / 2 - p.y * v.scale,
      }))
    },
    [size],
  )

  const fit = useCallback(() => {
    setView(fitViewport(positions, size))
  }, [positions, size])

  const commit = useCallback(
    (next: CanvasPositions) => {
      setSaved(next)
      writeSaved(projectId, next)
    },
    [projectId],
  )

  const moveNode = useCallback((id: string, to: Point) => {
    setTouched(true)
    setSaved((prev) => ({ ...prev, [id]: to }))
  }, [])

  const persist = useCallback(() => {
    setSaved((prev) => {
      writeSaved(projectId, prev)
      return prev
    })
  }, [projectId])

  const resetLayout = useCallback(() => {
    const base = defaultPositions(graph)
    commit({})
    setView(fitViewport(base, size))
  }, [graph, size, commit])

  const worldRect = useMemo(() => visibleWorldRect(view, size), [view, size])

  return {
    size,
    view,
    positions,
    worldRect,
    panBy,
    zoomBy,
    zoomTo,
    centerOn,
    fit,
    moveNode,
    persist,
    resetLayout,
  }
}

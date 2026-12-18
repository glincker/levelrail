import type { RefObject } from 'react'
import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
} from 'react'
import type { ProjectTopologyGraph } from '../types/projectTopology'
import {
  type CanvasPositions,
  type Point,
  type Viewport,
  clampScale,
  defaultPositions,
  fitViewport,
  type Insets,
  mergePositions,
  nodeIntersects,
  SETTLE_MS,
  parseSavedPositions,
  positionsStorageKey,
  visibleWorldRect,
  zoomAt,
} from '../lib/infraCanvasLayout'

// Matches the culling margin of visibleWorldRect, so a settle covers a pan.
const CULL_MARGIN = 120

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

export interface FitOptions {
  // A docked sheet narrows the map: keep the zoom, the host pans instead.
  holdFit?: boolean
  fitWith?: typeof fitViewport
}

// Owns pan/zoom, node positions and their per-project persistence. Live
// pan and wheel zoom write the layer transform in one rAF per frame and
// commit `view` to React only when movement settles, so a pan never
// re-renders the map.
export function useInfraCanvas(
  projectId: string,
  graph: ProjectTopologyGraph,
  containerRef: RefObject<HTMLDivElement | null>,
  layerRef: RefObject<HTMLDivElement | null>,
  placements?: CanvasPositions,
  inset?: Insets,
  options: FitOptions = {},
) {
  const { holdFit = false, fitWith = fitViewport } = options
  const [size, setSize] = useState({ width: 0, height: 0 })
  const [view, setView] = useState<Viewport>({ x: 0, y: 0, scale: 1 })
  const [saved, setSaved] = useState<CanvasPositions>(() =>
    readSaved(projectId),
  )
  // Auto-fit follows the graph until the user pans, zooms or drags a node.
  const [touched, setTouched] = useState(false)
  const [fitInputs, setFitInputs] = useState<unknown[]>([])
  const live = useRef<Viewport>(view)
  const settled = useRef<Viewport>(view)
  const touchedRef = useRef(false)
  const gesture = useRef(false)
  const raf = useRef(0)
  const timer = useRef(0)
  const culled = useRef(false)
  const watchers = useRef(new Set<(v: Viewport) => void>())

  const positions = useMemo(
    () => mergePositions(graph, { ...placements, ...saved }),
    [graph, saved, placements],
  )

  const writeLayer = useCallback(
    (v: Viewport) => {
      const el = layerRef.current
      if (el) {
        el.style.transform = `translate3d(${v.x}px, ${v.y}px, 0) scale(${v.scale})`
      }
      watchers.current.forEach((fn) => fn(v))
    },
    [layerRef],
  )

  // Settled state is the source of truth after any commit.
  useLayoutEffect(() => {
    live.current = view
    settled.current = view
    writeLayer(view)
  }, [view, writeLayer])

  // Lets the minimap follow a pan frame by frame without a React commit.
  const watchView = useCallback((fn: (v: Viewport) => void) => {
    watchers.current.add(fn)
    return () => {
      watchers.current.delete(fn)
    }
  }, [])

  const settle = useCallback(() => {
    window.clearTimeout(timer.current)
    timer.current = 0
    const v = live.current
    if (v === settled.current) return
    settled.current = v
    setView(v)
    if (!touchedRef.current) {
      touchedRef.current = true
      setTouched(true)
    }
  }, [])

  useEffect(
    () => () => {
      window.cancelAnimationFrame(raf.current)
      window.clearTimeout(timer.current)
    },
    [],
  )

  const moveLive = useCallback(
    (next: Viewport) => {
      live.current = next
      touchedRef.current = true
      if (!raf.current) {
        raf.current = window.requestAnimationFrame(() => {
          raf.current = 0
          writeLayer(live.current)
        })
      }
      if (gesture.current) {
        // Only re-cull mid drag when the screen left the culled margin and
        // something is actually hidden.
        const s = settled.current
        const dx = Math.abs(next.x - s.x)
        const dy = Math.abs(next.y - s.y)
        if (culled.current && Math.max(dx, dy) > CULL_MARGIN * s.scale * 0.75) {
          settle()
        }
        return
      }
      window.clearTimeout(timer.current)
      timer.current = window.setTimeout(settle, SETTLE_MS)
    },
    [settle, writeLayer],
  )

  // Immediate path for buttons and keys: no gesture in flight.
  const commitNow = useCallback((next: Viewport) => {
    window.clearTimeout(timer.current)
    live.current = next
    settled.current = next
    touchedRef.current = true
    setTouched(true)
    setView(next)
  }, [])

  const beginPan = useCallback(() => {
    gesture.current = true
    window.clearTimeout(timer.current)
  }, [])

  const endPan = useCallback(() => {
    gesture.current = false
    settle()
  }, [settle])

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
    if (
      !touched &&
      !holdFit &&
      size.width > 0 &&
      Object.keys(positions).length > 0
    ) {
      setView(fitWith(positions, size, inset))
    }
  }

  useEffect(() => {
    const el = containerRef.current
    if (!el) return
    const onWheel = (e: WheelEvent) => {
      e.preventDefault()
      const v = live.current
      const rect = el.getBoundingClientRect()
      if (e.ctrlKey || e.metaKey) {
        const anchor = { x: e.clientX - rect.left, y: e.clientY - rect.top }
        moveLive({
          ...v,
          ...zoomAt(v, v.scale * Math.exp(-e.deltaY * 0.01), anchor),
        })
      } else {
        moveLive({ ...v, x: v.x - e.deltaX, y: v.y - e.deltaY })
      }
    }
    el.addEventListener('wheel', onWheel, { passive: false })
    return () => el.removeEventListener('wheel', onWheel)
  }, [containerRef, moveLive])

  const panBy = useCallback(
    (dx: number, dy: number) => {
      const v = live.current
      const next = { ...v, x: v.x + dx, y: v.y + dy }
      if (gesture.current) moveLive(next)
      else commitNow(next)
    },
    [moveLive, commitNow],
  )

  const zoomBy = useCallback(
    (factor: number) => {
      const v = live.current
      commitNow({
        ...v,
        ...zoomAt(v, clampScale(v.scale * factor), {
          x: size.width / 2,
          y: size.height / 2,
        }),
      })
    },
    [size, commitNow],
  )

  // Pinch step: zoom about an anchor, then drift by the midpoint travel.
  const transformBy = useCallback(
    (factor: number, anchor: Point, dx: number, dy: number) => {
      const v = live.current
      const z = zoomAt(v, v.scale * factor, anchor)
      moveLive({ scale: z.scale, x: z.x + dx, y: z.y + dy })
    },
    [moveLive],
  )

  const zoomTo = useCallback(
    (scale: number) => {
      const v = live.current
      commitNow({
        ...v,
        ...zoomAt(v, scale, { x: size.width / 2, y: size.height / 2 }),
      })
    },
    [size, commitNow],
  )

  // Puts a world point (from the minimap) in the middle of the screen.
  const centerOn = useCallback(
    (p: Point) => {
      const v = live.current
      commitNow({
        ...v,
        x: size.width / 2 - p.x * v.scale,
        y: size.height / 2 - p.y * v.scale,
      })
    },
    [size, commitNow],
  )

  const fit = useCallback(() => {
    setView(fitWith(positions, size, inset))
  }, [positions, size, inset, fitWith])

  // Hands the view back to auto-fit, so the next resize (full screen) refits too.
  const refit = useCallback(() => {
    setTouched(false)
    setView(fitWith(positions, size, inset))
  }, [positions, size, inset, fitWith])

  const commit = useCallback(
    (next: CanvasPositions) => {
      setSaved(next)
      writeSaved(projectId, next)
    },
    [projectId],
  )

  const moveNode = useCallback((id: string, to: Point) => {
    touchedRef.current = true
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
    setView(fitWith(base, size, inset))
  }, [graph, size, commit, inset, fitWith])

  const worldRect = useMemo(
    () => visibleWorldRect(view, size, CULL_MARGIN),
    [view, size],
  )

  // Tells a live pan whether anything is hidden, so it only re-culls then.
  useEffect(() => {
    culled.current = Object.values(positions).some(
      (p) => !nodeIntersects(p, worldRect),
    )
  }, [positions, worldRect])

  return {
    size,
    view,
    watchView,
    positions,
    worldRect,
    panBy,
    zoomBy,
    transformBy,
    zoomTo,
    centerOn,
    fit,
    restoreView: setView,
    touched,
    refit,
    moveNode,
    persist,
    resetLayout,
    beginPan,
    endPan,
  }
}

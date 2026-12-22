import type { RefObject } from 'react'
import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
} from 'react'
import { useReusedRecord } from '../lib/stableEntries'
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
  type PhoneLayout,
  nodeIntersects,
  SETTLE_MS,
  parseSavedPositions,
  PER_ROW,
  phoneNodesPerRow,
  positionsStorageKey,
  visibleWorldRect,
  zoomAt,
  type Rect,
} from '../lib/infraCanvasLayout'
import {
  CAMERA_EASE,
  CAMERA_FOCUS_MS,
  CAMERA_FOCUS_SCALE,
} from '../lib/canvasCameraConfig'
import { CANVAS_SCALE_VAR } from '../lib/canvasHitArea'
import { cubicBezier, focusViewport, runTween } from '../lib/canvasCamera'
import { shouldUploadLocal } from '../lib/canvasLayoutSave'
import type { CanvasLayoutSync } from './useCanvasLayoutSync'
import { usePrefersReducedMotion } from './usePrefersReducedMotion'

const ease = cubicBezier(...CAMERA_EASE)

// Matches the culling margin of visibleWorldRect, so a settle covers a pan.
const CULL_MARGIN = 120

// Phone rows are auto wrapped, so they get their own cache and never touch the desktop one.
const cacheKey = (projectId: string, phone: boolean) =>
  phone
    ? `${positionsStorageKey(projectId)}:phone`
    : positionsStorageKey(projectId)

function readSaved(projectId: string, phone: boolean): CanvasPositions {
  try {
    return parseSavedPositions(
      window.localStorage.getItem(cacheKey(projectId, phone)),
    )
  } catch {
    return {}
  }
}

function writeSaved(
  projectId: string,
  phone: boolean,
  positions: CanvasPositions,
) {
  try {
    window.localStorage.setItem(
      cacheKey(projectId, phone),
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
  // Phones wrap wide lanes to the width instead of one long row.
  phoneRows?: boolean
  // Open group members by id: phone rows leave room for their frames.
  phoneGroups?: readonly (readonly string[])[]
  // Per user server copy of dragged positions; local storage stays the cache.
  layoutSync?: CanvasLayoutSync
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
  const {
    holdFit = false,
    fitWith = fitViewport,
    phoneRows = false,
    phoneGroups,
    layoutSync,
  } = options
  const [size, setSize] = useState({ width: 0, height: 0 })
  const [view, setView] = useState<Viewport>({ x: 0, y: 0, scale: 1 })
  const [saved, setSaved] = useState<CanvasPositions>(() =>
    readSaved(projectId, phoneRows),
  )
  const savedRef = useRef(saved)
  const movedIds = useRef(new Set<string>())
  const moveFrame = useRef(0)
  const adopted = useRef('')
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
  const stopTween = useRef<(() => void) | null>(null)
  const reduced = usePrefersReducedMotion()

  const perRow = useMemo(
    () => (phoneRows ? phoneNodesPerRow(size.width) : PER_ROW),
    [phoneRows, size.width],
  )
  const phone = useMemo<PhoneLayout | undefined>(
    () => (phoneRows ? { groups: phoneGroups ?? [] } : undefined),
    [phoneRows, phoneGroups],
  )
  // A status tick relays the graph; unmoved cards keep their point object.
  const positions = useReusedRecord(
    useMemo(
      () => mergePositions(graph, { ...placements, ...saved }, perRow, phone),
      [graph, saved, placements, perRow, phone],
    ),
  )

  const writeLayer = useCallback(
    (v: Viewport) => {
      const el = layerRef.current
      if (el) {
        el.style.transform = `translate3d(${v.x}px, ${v.y}px, 0) scale(${v.scale})`
        // Controls read this to size touch hit areas without a React commit per frame.
        el.style.setProperty(CANVAS_SCALE_VAR, String(v.scale))
      }
      watchers.current.forEach((fn) => fn(v))
    },
    [layerRef],
  )

  // A user gesture or key wins over a running camera move: keep where it got to.
  const cancelTween = useCallback((commit: boolean) => {
    const stop = stopTween.current
    if (!stop) return
    stopTween.current = null
    stop()
    if (commit) {
      const v = live.current
      settled.current = v
      touchedRef.current = true
      setTouched(true)
      setView(v)
    }
  }, [])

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
      stopTween.current?.()
    },
    [],
  )

  const moveLive = useCallback(
    (next: Viewport) => {
      if (stopTween.current) cancelTween(false)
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
    [settle, writeLayer, cancelTween],
  )

  // Immediate path for buttons and keys: no gesture in flight.
  const commitNow = useCallback((next: Viewport) => {
    window.clearTimeout(timer.current)
    if (stopTween.current) {
      stopTween.current()
      stopTween.current = null
    }
    live.current = next
    settled.current = next
    touchedRef.current = true
    setTouched(true)
    setView(next)
  }, [])

  const beginPan = useCallback(() => {
    cancelTween(true)
    gesture.current = true
    window.clearTimeout(timer.current)
  }, [cancelTween])

  const rectCache = useRef<DOMRect | null>(null)

  const endPan = useCallback(() => {
    gesture.current = false
    settle()
  }, [settle])

  useEffect(() => {
    const el = containerRef.current
    if (!el) return
    const measure = () => {
      rectCache.current = el.getBoundingClientRect()
      setSize({ width: el.clientWidth, height: el.clientHeight })
    }
    measure()
    const ro = new ResizeObserver(measure)
    ro.observe(el)
    // Scrolling moves the box without resizing it, so refresh the cached rect.
    const refresh = () => {
      rectCache.current = el.getBoundingClientRect()
    }
    window.addEventListener('scroll', refresh, { capture: true, passive: true })
    window.addEventListener('resize', refresh)
    return () => {
      ro.disconnect()
      window.removeEventListener('scroll', refresh, { capture: true })
      window.removeEventListener('resize', refresh)
    }
  }, [containerRef])

  if (
    fitInputs[0] !== positions ||
    fitInputs[1] !== size ||
    fitInputs[2] !== inset
  ) {
    setFitInputs([positions, size, inset])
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
      const rect = rectCache.current ?? el.getBoundingClientRect()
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

  // Eases the camera to a view with no React commit per frame, one commit at the end.
  const animateTo = useCallback(
    (target: Viewport, onDone?: () => void) => {
      cancelTween(false)
      if (reduced || size.width === 0) {
        commitNow(target)
        onDone?.()
        return
      }
      stopTween.current = runTween({
        from: live.current,
        to: target,
        size,
        ms: CAMERA_FOCUS_MS,
        ease,
        onFrame: (v) => {
          live.current = v
          writeLayer(v)
        },
        onDone: (v) => {
          stopTween.current = null
          commitNow(v)
          onDone?.()
        },
      })
    },
    [reduced, size, commitNow, writeLayer, cancelTween],
  )

  const focusOn = useCallback(
    (rect: Rect, onDone?: () => void) =>
      animateTo(focusViewport(rect, size, inset, CAMERA_FOCUS_SCALE), onDone),
    [animateTo, size, inset],
  )

  const getView = useCallback(() => live.current, [])

  const fit = useCallback(() => {
    cancelTween(false)
    setView(fitWith(positions, size, inset))
  }, [positions, size, inset, fitWith, cancelTween])

  // Hands the view back to auto-fit, so the next resize (full screen) refits too.
  const refit = useCallback(() => {
    cancelTween(false)
    setTouched(false)
    setView(fitWith(positions, size, inset))
  }, [positions, size, inset, fitWith, cancelTween])

  const commit = useCallback(
    (next: CanvasPositions) => {
      savedRef.current = next
      setSaved(next)
      writeSaved(projectId, phoneRows, next)
    },
    [projectId, phoneRows],
  )

  const moveNode = useCallback((id: string, to: Point) => {
    touchedRef.current = true
    setTouched(true)
    movedIds.current.add(id)
    savedRef.current = { ...savedRef.current, [id]: to }
    // One state commit per frame however many pointer moves arrive.
    if (moveFrame.current) return
    moveFrame.current = requestAnimationFrame(() => {
      moveFrame.current = 0
      setSaved(savedRef.current)
    })
  }, [])

  // Drag end: cache locally and queue only the moved ids for the server.
  const persist = useCallback(() => {
    if (moveFrame.current) {
      cancelAnimationFrame(moveFrame.current)
      moveFrame.current = 0
    }
    setSaved(savedRef.current)
    writeSaved(projectId, phoneRows, savedRef.current)
    for (const id of movedIds.current) {
      const to = savedRef.current[id]
      if (to) layoutSync?.queueMove(id, to)
    }
    movedIds.current.clear()
  }, [projectId, phoneRows, layoutSync])

  // The first server answer per project replaces the cache, or seeds an empty row.
  const serverPositions = layoutSync?.server
  const uploadLocal = layoutSync?.uploadLocal
  useEffect(() => {
    if (!serverPositions || adopted.current === projectId) return
    adopted.current = projectId
    if (shouldUploadLocal(serverPositions, savedRef.current)) {
      uploadLocal?.(savedRef.current)
      return
    }
    // One-shot adoption of the server copy when it first arrives.
    // eslint-disable-next-line react-hooks/set-state-in-effect
    if (Object.keys(serverPositions).length > 0) commit(serverPositions)
  }, [serverPositions, projectId, uploadLocal, commit])

  const resetSaved = layoutSync?.reset
  const resetLayout = useCallback(() => {
    const base = defaultPositions(graph, perRow, phone)
    commit({})
    resetSaved?.()
    setView(fitWith(base, size, inset))
  }, [graph, size, commit, inset, fitWith, perRow, phone, resetSaved])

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
    perRow,
    phone,
    worldRect,
    panBy,
    zoomBy,
    transformBy,
    zoomTo,
    centerOn,
    fit,
    restoreView: setView,
    animateTo,
    focusOn,
    stopCamera: useCallback(() => cancelTween(true), [cancelTween]),
    getView,
    touched,
    refit,
    moveNode,
    persist,
    resetLayout,
    beginPan,
    endPan,
  }
}

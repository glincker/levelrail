import { useCallback, useRef } from 'react'
import type { PointerEvent, RefObject } from 'react'
import type { Point } from '../lib/infraCanvasLayout'

interface PinchTarget {
  beginPan: () => void
  endPan: () => void
  transformBy: (factor: number, anchor: Point, dx: number, dy: number) => void
}

// Two-finger pinch zoom plus drag, on capture handlers so a finger resting on a node still counts.
// Runs through the canvas rAF path, so a gesture never commits React state mid-move.
export function useCanvasPinch(
  containerRef: RefObject<HTMLDivElement | null>,
  target: PinchTarget,
  onStart: () => void,
) {
  const pointers = useRef(new Map<number, Point>())
  const pinching = useRef(false)
  const { beginPan, endPan, transformBy } = target

  const geometry = useCallback(() => {
    const [a, b] = [...pointers.current.values()]
    if (!a || !b) return null
    return {
      dist: Math.hypot(a.x - b.x, a.y - b.y),
      mid: { x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 },
    }
  }, [])

  const down = useCallback(
    (e: PointerEvent<HTMLDivElement>) => {
      if (e.pointerType !== 'touch') return
      pointers.current.set(e.pointerId, { x: e.clientX, y: e.clientY })
      if (pointers.current.size === 2 && !pinching.current) {
        pinching.current = true
        onStart()
        beginPan()
      }
    },
    [beginPan, onStart],
  )

  const move = useCallback(
    (e: PointerEvent<HTMLDivElement>) => {
      const prev = pointers.current.get(e.pointerId)
      if (!prev || !pinching.current) return
      const before = geometry()
      pointers.current.set(e.pointerId, { x: e.clientX, y: e.clientY })
      const after = geometry()
      const rect = containerRef.current?.getBoundingClientRect()
      if (!before || !after || !rect || before.dist === 0) return
      transformBy(
        after.dist / before.dist,
        { x: after.mid.x - rect.left, y: after.mid.y - rect.top },
        after.mid.x - before.mid.x,
        after.mid.y - before.mid.y,
      )
    },
    [containerRef, geometry, transformBy],
  )

  const up = useCallback(
    (e: PointerEvent<HTMLDivElement>) => {
      if (!pointers.current.delete(e.pointerId)) return
      if (pinching.current && pointers.current.size < 2) {
        pinching.current = false
        endPan()
      }
    },
    [endPan],
  )

  return {
    handlers: {
      onPointerDownCapture: down,
      onPointerMoveCapture: move,
      onPointerUpCapture: up,
      onPointerCancelCapture: up,
    },
    isPinching: () => pinching.current,
  }
}

// ref: 1d5210bfacdc

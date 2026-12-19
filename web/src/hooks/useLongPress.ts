import { useCallback, useEffect, useRef } from 'react'
import { useStableCallback } from './useStableCallback'
import type { MouseEvent, PointerEvent } from 'react'

// Long enough that a tap or the start of a drag never trips it, short enough to feel direct.
export const LONG_PRESS_MS = Number(import.meta.env.VITE_LONG_PRESS_MS ?? 500)
// A finger always wobbles a little: only real travel counts as a drag.
export const LONG_PRESS_MOVE_PX = Number(
  import.meta.env.VITE_LONG_PRESS_MOVE_PX ?? 8,
)

interface Press {
  id: number
  x: number
  y: number
}

// Touch-only long press that stays out of drag and pan: it cancels on travel,
// on a second finger and on release, and swallows the iOS context menu only
// while a press is live or has just fired.
export function useLongPress(onLongPress: () => void, enabled = true) {
  const press = useRef<Press | null>(null)
  const timer = useRef<number | undefined>(undefined)
  const fired = useRef(false)
  const fire = useStableCallback(onLongPress)

  const cancel = useCallback(() => {
    window.clearTimeout(timer.current)
    timer.current = undefined
    press.current = null
  }, [])

  // A second pointer anywhere means pinch or two finger pan, never a press.
  useEffect(() => {
    const onOther = (e: globalThis.PointerEvent) => {
      if (press.current && e.pointerId !== press.current.id) cancel()
    }
    window.addEventListener('pointerdown', onOther, true)
    return () => {
      window.removeEventListener('pointerdown', onOther, true)
      cancel()
    }
  }, [cancel])

  const onPointerDown = (e: PointerEvent) => {
    fired.current = false
    if (!enabled || e.pointerType !== 'touch') return
    cancel()
    press.current = { id: e.pointerId, x: e.clientX, y: e.clientY }
    timer.current = window.setTimeout(() => {
      timer.current = undefined
      fired.current = true
      fire()
    }, LONG_PRESS_MS)
  }

  const onPointerMove = (e: PointerEvent) => {
    const p = press.current
    if (!p || e.pointerId !== p.id) return
    if (Math.hypot(e.clientX - p.x, e.clientY - p.y) > LONG_PRESS_MOVE_PX)
      cancel()
  }

  const onPointerEnd = () => cancel()

  const onContextMenu = (e: MouseEvent) => {
    if (press.current || fired.current) {
      e.preventDefault()
      e.stopPropagation()
    }
  }

  // The release after a fired press must not select the card; the flag clears on the next press.
  const consumeFired = () => fired.current

  return {
    handlers: {
      onPointerDown,
      onPointerMove,
      onPointerUp: onPointerEnd,
      onPointerCancel: onPointerEnd,
      onContextMenu,
    },
    consumeFired,
  }
}

// ref: a761261eb87e

import { useRef } from 'react'
import type { PointerEvent } from 'react'
import { PlusGlassIcon } from '@thesvg/ui-react'
import {
  NODE_HEIGHT,
  NODE_WIDTH,
  type Point,
} from '../../lib/infraCanvasLayout'

const HANDLE = 20

// Pointer-only shortcut: keyboard and screen reader users connect with the form.
export function InfraCanvasConnectHandle({
  appId,
  position,
  scale,
  title,
  onDrag,
  onDrop,
}: {
  appId: string
  position: Point
  scale: number
  title: string
  onDrag: (line: { from: Point; to: Point } | null) => void
  onDrop: (appId: string, targetId: string, at: Point) => void
}) {
  const start = useRef<Point | null>(null)
  const from = {
    x: position.x + NODE_WIDTH,
    y: position.y + NODE_HEIGHT / 2,
  }

  const finish = () => {
    start.current = null
    onDrag(null)
  }

  return (
    <span
      aria-hidden="true"
      title={title}
      data-connect-handle={appId}
      onPointerDown={(e: PointerEvent<HTMLSpanElement>) => {
        if (e.button !== 0) return
        e.stopPropagation()
        e.currentTarget.setPointerCapture(e.pointerId)
        start.current = { x: e.clientX, y: e.clientY }
      }}
      onPointerMove={(e) => {
        const s = start.current
        if (!s) return
        e.stopPropagation()
        onDrag({
          from,
          to: {
            x: from.x + (e.clientX - s.x) / scale,
            y: from.y + (e.clientY - s.y) / scale,
          },
        })
      }}
      onPointerUp={(e) => {
        if (!start.current) return
        e.stopPropagation()
        const target = document
          .elementFromPoint(e.clientX, e.clientY)
          ?.closest('[data-node-id]')
          ?.getAttribute('data-node-id')
        finish()
        if (target && target !== appId)
          onDrop(appId, target, { x: e.clientX, y: e.clientY })
      }}
      onPointerCancel={finish}
      // World coordinates are dynamic per node, same as the card.
      style={{
        width: HANDLE,
        height: HANDLE,
        transform: `translate3d(${from.x - HANDLE / 2}px, ${from.y - HANDLE / 2}px, 0)`,
      }}
      className="absolute left-0 top-0 flex touch-none cursor-crosshair items-center justify-center rounded-full border border-border bg-card text-muted-foreground hover:border-ring hover:text-foreground"
    >
      <PlusGlassIcon className="size-3" />
    </span>
  )
}

// ref: 25be81da31dd

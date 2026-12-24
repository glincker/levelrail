import { useEffect, useRef, type KeyboardEvent, type RefObject } from 'react'
import {
  AVATAR_OUTPUT_PX,
  clampView,
  drawCrop,
  type CropView,
} from '../../lib/avatarImage'

const KEY_STEP = 0.02
const MOVES: Record<string, readonly [number, number]> = {
  ArrowLeft: [-KEY_STEP, 0],
  ArrowRight: [KEY_STEP, 0],
  ArrowUp: [0, -KEY_STEP],
  ArrowDown: [0, KEY_STEP],
}

// The canvas shown here is the one uploaded, so the preview cannot differ from the result.
export function AvatarCropper({
  image,
  view,
  onViewChange,
  canvasRef,
  label,
}: {
  image: ImageBitmap
  view: CropView
  onViewChange: (view: CropView) => void
  canvasRef: RefObject<HTMLCanvasElement | null>
  label: string
}) {
  const drag = useRef<{ x: number; y: number } | null>(null)

  useEffect(() => {
    if (canvasRef.current) drawCrop(canvasRef.current, image, view)
  }, [canvasRef, image, view])

  function move(dx: number, dy: number) {
    onViewChange(
      clampView(image.width, image.height, {
        ...view,
        x: view.x + dx,
        y: view.y + dy,
      }),
    )
  }

  function onKeyDown(e: KeyboardEvent) {
    const step = MOVES[e.key]
    if (!step) return
    e.preventDefault()
    move(step[0], step[1])
  }

  return (
    <button
      type="button"
      aria-label={label}
      data-testid="avatar-cropper"
      onKeyDown={onKeyDown}
      onPointerDown={(e) => {
        e.currentTarget.setPointerCapture(e.pointerId)
        drag.current = { x: e.clientX, y: e.clientY }
      }}
      onPointerMove={(e) => {
        if (!drag.current) return
        const side = e.currentTarget.clientWidth || 1
        move(
          (e.clientX - drag.current.x) / side,
          (e.clientY - drag.current.y) / side,
        )
        drag.current = { x: e.clientX, y: e.clientY }
      }}
      onPointerUp={() => {
        drag.current = null
      }}
      onPointerCancel={() => {
        drag.current = null
      }}
      className="absolute inset-0 cursor-grab touch-none rounded-full outline-none focus-visible:ring-2 focus-visible:ring-ring active:cursor-grabbing"
    >
      <canvas
        ref={canvasRef}
        width={AVATAR_OUTPUT_PX}
        height={AVATAR_OUTPUT_PX}
        className="size-full rounded-full"
      />
    </button>
  )
}

// ref: 889ec459a4d0

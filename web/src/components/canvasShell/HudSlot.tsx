import type { ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { useCanvasHud, type HudSlotName } from './hudContext'

export function HudSlot({
  name,
  children,
}: {
  name: HudSlotName
  children: ReactNode
}) {
  const hud = useCanvasHud()
  if (!hud) return <>{children}</>
  const target = hud.slots[name]
  return target ? createPortal(children, target) : null
}

// ref: b4fc9f2cbd29

import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
  type PointerEvent,
  type ReactNode,
} from 'react'
import {
  MaximizeGlassIcon,
  MinusGlassIcon,
  PlusGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { MAX_SCALE } from '@/lib/infraCanvasLayout'
import { cn } from '@/lib/utils'
import { useCanvasHud } from '../../canvasShell/hudContext'
import { HudSlot } from '../../canvasShell/HudSlot'

// Auto fit never enlarges past natural size; only manual zoom does.
const FIT_MAX = Math.min(
  1,
  Number(import.meta.env.VITE_ZONES_FIT_MAX_SCALE) || 1,
)
const FIT_MIN = Number(import.meta.env.VITE_ZONES_FIT_MIN_SCALE) || 0.8
// Narrow screens stack and scroll at natural size.
const NARROW_PX = 640
const STEP = 1.2
const clamp = (v: number, lo: number, hi: number) =>
  Math.min(hi, Math.max(lo, v))

// Centres the zones and scales them to the space, with the map's pan and zoom gestures.
export function ZoneStage({
  children,
  linked,
}: {
  children: ReactNode
  // Leaves room under the cards for the lines between them.
  linked?: boolean
}) {
  const t = useUntypedNamespaceT('canvas')
  const hud = useCanvasHud()
  const box = useRef<HTMLDivElement>(null)
  const content = useRef<HTMLDivElement>(null)
  const drag = useRef<{ x: number; y: number } | null>(null)
  const [fit, setFit] = useState(1)
  // Null follows the fit; a number is the user's own zoom.
  const [own, setOwn] = useState<number | null>(null)
  const scale = own ?? fit

  const measure = useCallback(() => {
    const outer = box.current
    const inner = content.current
    if (!outer || !inner) return
    inner.style.zoom = '1'
    const wide = outer.clientWidth >= NARROW_PX
    // One row wins over wrapping whenever it still fits at a readable scale.
    inner.style.maxWidth = wide ? 'none' : ''
    if (inner.offsetWidth * FIT_MIN > outer.clientWidth) {
      inner.style.maxWidth = ''
    }
    const { offsetWidth: w, offsetHeight: h } = inner
    if (w && h && wide) {
      const next = Math.min(outer.clientWidth / w, outer.clientHeight / h)
      setFit(clamp(next, FIT_MIN, FIT_MAX))
    } else setFit(1)
    inner.style.zoom = String(own ?? inner.dataset.fit ?? 1)
  }, [own])

  useLayoutEffect(() => {
    measure()
    const outer = box.current
    if (!outer || typeof ResizeObserver === 'undefined') return
    const ro = new ResizeObserver(measure)
    ro.observe(outer)
    return () => ro.disconnect()
  }, [measure, children])

  useLayoutEffect(() => {
    const inner = content.current
    if (!inner) return
    inner.dataset.fit = String(fit)
    inner.style.zoom = String(scale)
  }, [fit, scale])

  const zoomBy = useCallback(
    (factor: number) =>
      setOwn((v) => clamp((v ?? fit) * factor, FIT_MIN / 2, MAX_SCALE)),
    [fit],
  )

  useEffect(() => {
    const el = box.current
    if (!el) return
    const onWheel = (e: WheelEvent) => {
      if (!e.ctrlKey && !e.metaKey) return
      e.preventDefault()
      zoomBy(Math.exp(-e.deltaY * 0.01))
    }
    el.addEventListener('wheel', onWheel, { passive: false })
    return () => el.removeEventListener('wheel', onWheel)
  }, [zoomBy])

  const onPointerDown = (e: PointerEvent) => {
    const target = e.target as HTMLElement
    if (e.pointerType === 'touch' || e.button !== 0) return
    if (target.closest('a, button, article, h2, h3')) return
    drag.current = { x: e.clientX, y: e.clientY }
    e.currentTarget.setPointerCapture(e.pointerId)
  }

  return (
    <div className="relative min-h-0 flex-1 bg-[radial-gradient(circle,var(--color-border)_1px,transparent_1px)] bg-[size:24px_24px]">
      <div
        ref={box}
        role="group"
        aria-label={t('zones.stage')}
        tabIndex={0}
        onPointerDown={onPointerDown}
        onPointerMove={(e) => {
          if (!drag.current) return
          e.currentTarget.scrollLeft -= e.clientX - drag.current.x
          e.currentTarget.scrollTop -= e.clientY - drag.current.y
          drag.current = { x: e.clientX, y: e.clientY }
        }}
        onPointerUp={() => (drag.current = null)}
        onPointerCancel={() => (drag.current = null)}
        className={cn(
          'absolute flex cursor-grab overflow-auto focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none focus-visible:ring-inset active:cursor-grabbing',
          hud
            ? 'inset-x-0 top-(--hud-top,0px) bottom-(--hud-bottom,0px) md:left-16'
            : 'inset-0',
        )}
      >
        <div
          ref={content}
          className={cn(
            'relative m-auto flex w-max max-w-6xl shrink-0 flex-wrap items-stretch justify-center gap-4 p-6 max-sm:w-full max-sm:p-3 max-sm:pb-20',
            linked && 'sm:pb-24',
          )}
        >
          {children}
        </div>
      </div>
      <HudSlot name="bottom-right">
        <div
          className={cn(
            'glass glass-regular flex items-center gap-1 rounded-xl p-1 max-sm:hidden',
            !hud && 'absolute bottom-3 left-3',
          )}
        >
          <Button
            type="button"
            variant="ghost"
            size="icon-sm"
            aria-label={t('zones.zoom.out')}
            onClick={() => zoomBy(1 / STEP)}
          >
            <MinusGlassIcon className="size-4" aria-hidden="true" />
          </Button>
          <span className="w-12 text-center text-xs tabular-nums">
            {Math.round(scale * 100)}%
          </span>
          <Button
            type="button"
            variant="ghost"
            size="icon-sm"
            aria-label={t('zones.zoom.in')}
            onClick={() => zoomBy(STEP)}
          >
            <PlusGlassIcon className="size-4" aria-hidden="true" />
          </Button>
          <Button
            type="button"
            variant="ghost"
            size="icon-sm"
            aria-label={t('zones.zoom.fit')}
            onClick={() => setOwn(null)}
          >
            <MaximizeGlassIcon className="size-4" aria-hidden="true" />
          </Button>
        </div>
      </HudSlot>
    </div>
  )
}

// ref: 61cabb52cffc

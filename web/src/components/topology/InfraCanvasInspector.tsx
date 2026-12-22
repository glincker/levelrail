import {
  useEffect,
  useRef,
  useState,
  type ComponentProps,
  type PointerEvent,
} from 'react'
import { useTranslation } from 'react-i18next'
import {
  GripGlassIcon,
  Maximize2GlassIcon,
  Minimize2GlassIcon,
  PanelLeftGlassIcon,
  PinGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { useFocusRestore } from '@/hooks/useFocusRestore'
import { InfraCanvasPanel } from './InfraCanvasPanel'

type PanelProps = Omit<
  ComponentProps<typeof InfraCanvasPanel>,
  'embedded' | 'chrome' | 'headerProps'
>

const NUDGE = 16
// Stacking per panel rank; the focused panel takes the top one.
const LAYER = ['z-20', 'z-[21]', 'z-[22]'] as const

// Floating window over the canvas: drag by its header, dock to the right
// edge, pin so background clicks keep it open, widen for logs and metrics.
export function InfraCanvasInspector({
  belowOverlay = false,
  pinned,
  onPinnedChange,
  stagger = 0,
  layer = 0,
  onRaise,
  ...panel
}: PanelProps & {
  // Offset of a second or third panel, so they open side by side, not stacked.
  stagger?: number
  layer?: number
  onRaise?: () => void
  // Starts under the host's floating Create button instead of over it.
  belowOverlay?: boolean
  pinned: boolean
  onPinnedChange: (pinned: boolean) => void
}) {
  const { t } = useTranslation('infraCanvas')
  const [docked, setDocked] = useState(false)
  const [wide, setWide] = useState(false)
  const offset = useRef({ x: -stagger, y: stagger })
  const boxRef = useRef<HTMLDivElement>(null)
  useFocusRestore(true, {
    inside: (el) => boxRef.current?.contains(el) ?? false,
  })
  const drag = useRef<{
    px: number
    py: number
    ox: number
    oy: number
  } | null>(null)

  // Applied straight to the element so dragging never re-renders the tab bodies.
  const apply = () => {
    const el = boxRef.current
    if (!el) return
    el.style.transform = docked
      ? ''
      : `translate3d(${offset.current.x}px, ${offset.current.y}px, 0)`
  }

  // Keyboard users land in the panel; closing hands focus back to the card.
  useEffect(() => {
    boxRef.current?.focus({ preventScroll: true })
  }, [])

  useEffect(() => {
    apply()
    // Only the opening offset; later moves come from the pointer.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  const onDown = (e: PointerEvent<HTMLDivElement>) => {
    if (docked || e.button !== 0) return
    if ((e.target as HTMLElement).closest('button:not([data-grip]), a')) return
    e.currentTarget.setPointerCapture(e.pointerId)
    drag.current = {
      px: e.clientX,
      py: e.clientY,
      ox: offset.current.x,
      oy: offset.current.y,
    }
  }
  const onMove = (e: PointerEvent<HTMLDivElement>) => {
    const d = drag.current
    if (!d) return
    offset.current = { x: d.ox + e.clientX - d.px, y: d.oy + e.clientY - d.py }
    apply()
  }
  const onUp = () => {
    drag.current = null
  }

  const toggleDock = () => {
    setDocked((v) => !v)
    offset.current = { x: 0, y: 0 }
    if (boxRef.current) boxRef.current.style.transform = ''
  }

  return (
    <div
      ref={boxRef}
      role="dialog"
      aria-modal="false"
      tabIndex={-1}
      aria-label={t('panel.label', { name: panel.node.label })}
      onPointerDown={(e) => {
        e.stopPropagation()
        onRaise?.()
      }}
      onFocusCapture={onRaise}
      onKeyDown={(e) => {
        if (e.key !== 'Escape') return
        e.preventDefault()
        if (!pinned) panel.onClose()
      }}
      className={cn(
        LAYER[Math.min(layer, LAYER.length - 1)],
        'menu-surface flex flex-col overflow-hidden text-popover-foreground outline-none',
        docked
          ? 'absolute inset-y-0 right-0'
          : belowOverlay
            ? 'absolute right-3 top-14 max-h-[calc(100%-4.5rem)] rounded-2xl'
            : 'absolute right-3 top-3 max-h-[calc(100%-1.5rem)] rounded-2xl',
        wide
          ? 'w-[min(52rem,calc(100%-1.5rem))]'
          : 'w-[min(30rem,calc(100%-1.5rem))]',
      )}
    >
      <InfraCanvasPanel
        {...panel}
        embedded
        headerProps={{
          onPointerDown: onDown,
          onPointerMove: onMove,
          onPointerUp: onUp,
          className: docked ? undefined : 'cursor-grab active:cursor-grabbing',
        }}
        chrome={
          <div className="flex shrink-0 items-center gap-0.5">
            {docked ? null : (
              <Button
                variant="ghost"
                size="icon-sm"
                className="size-8"
                data-grip=""
                aria-label={t('inspector.move')}
                title={t('inspector.moveHint')}
                onKeyDown={(e) => {
                  const d: Record<string, [number, number]> = {
                    ArrowLeft: [-NUDGE, 0],
                    ArrowRight: [NUDGE, 0],
                    ArrowUp: [0, -NUDGE],
                    ArrowDown: [0, NUDGE],
                  }
                  const step = d[e.key]
                  if (!step) return
                  e.preventDefault()
                  offset.current = {
                    x: offset.current.x + step[0],
                    y: offset.current.y + step[1],
                  }
                  apply()
                }}
              >
                <GripGlassIcon className="size-4" aria-hidden="true" />
              </Button>
            )}
            <Button
              variant={pinned ? 'secondary' : 'ghost'}
              size="icon-sm"
              className="size-8"
              aria-pressed={pinned}
              aria-label={t('inspector.pin')}
              title={t('inspector.pin')}
              onClick={() => onPinnedChange(!pinned)}
            >
              <PinGlassIcon className="size-4" aria-hidden="true" />
            </Button>
            <Button
              variant={docked ? 'secondary' : 'ghost'}
              size="icon-sm"
              className="size-8"
              aria-pressed={docked}
              aria-label={t('inspector.dock')}
              title={t('inspector.dock')}
              onClick={toggleDock}
            >
              <PanelLeftGlassIcon
                className="size-4 -scale-x-100"
                aria-hidden="true"
              />
            </Button>
            <Button
              variant="ghost"
              size="icon-sm"
              className="size-8"
              aria-pressed={wide}
              aria-label={wide ? t('inspector.narrow') : t('inspector.expand')}
              title={wide ? t('inspector.narrow') : t('inspector.expand')}
              onClick={() => setWide((v) => !v)}
            >
              {wide ? (
                <Minimize2GlassIcon className="size-4" aria-hidden="true" />
              ) : (
                <Maximize2GlassIcon className="size-4" aria-hidden="true" />
              )}
            </Button>
          </div>
        }
      />
    </div>
  )
}

// ref: ce3c3488a4fc

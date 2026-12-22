import {
  useCallback,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from 'react'
import { MenuGlassIcon, XGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'
import { CanvasHudContext, type HudSlotName } from './hudContext'

const CLUSTER =
  'pointer-events-auto flex max-w-full min-w-0 items-center gap-2 rounded-xl border border-border bg-card/95 p-1 shadow-md'
const SLOT =
  'flex max-w-full min-w-0 flex-wrap items-center gap-2 empty:hidden [&>*]:pointer-events-auto'

// The one owner of the floating chrome on a canvas view: wrapping rows, so clusters cannot overlap.
// Under md everything but the start cluster folds into one menu.
export function CanvasHud({
  active,
  start,
  end,
  children,
}: {
  active: boolean
  start: ReactNode
  end: ReactNode
  children: ReactNode
}) {
  const t = useUntypedNamespaceT('canvas')
  const [open, setOpen] = useState(false)
  const [slots, setSlots] = useState<
    Partial<Record<HudSlotName, HTMLElement | null>>
  >({})
  const [edges, setEdges] = useState({ top: 0, bottom: 0 })
  const root = useRef<HTMLDivElement>(null)
  const top = useRef<HTMLDivElement>(null)
  const bottom = useRef<HTMLDivElement>(null)
  const [{ topCenter, notice, bottomLeft, bottomCenter, bottomRight }] =
    useState(() => {
      const make = (name: HudSlotName) => (el: HTMLDivElement | null) => {
        setSlots((s) => (s[name] === el ? s : { ...s, [name]: el }))
      }
      return {
        topCenter: make('top-center'),
        notice: make('notice'),
        bottomLeft: make('bottom-left'),
        bottomCenter: make('bottom-center'),
        bottomRight: make('bottom-right'),
      }
    })

  const measure = useCallback(() => {
    const box = root.current
    const head = top.current
    const foot = bottom.current
    // An open phone menu covers the canvas, it must not refit it.
    if (!box || !head || !foot || open) return
    const next = {
      top: head.offsetTop + head.offsetHeight,
      bottom: foot.offsetHeight ? box.clientHeight - foot.offsetTop : 0,
    }
    box.parentElement?.style.setProperty('--hud-top', `${next.top}px`)
    box.parentElement?.style.setProperty('--hud-bottom', `${next.bottom}px`)
    setEdges((e) => (e.top === next.top && e.bottom === next.bottom ? e : next))
  }, [open])

  useLayoutEffect(() => {
    if (!active) return
    measure()
    if (typeof ResizeObserver === 'undefined') return
    const ro = new ResizeObserver(measure)
    for (const el of [root.current, top.current, bottom.current])
      if (el) ro.observe(el)
    return () => ro.disconnect()
  }, [active, measure])

  const value = useMemo(
    () => (active ? { slots, ...edges } : null),
    [active, slots, edges],
  )
  const folded = !open && 'max-md:hidden'
  return (
    <CanvasHudContext value={value}>
      {children}
      {active ? (
        <div
          ref={root}
          data-canvas-hud=""
          className={cn(
            'pointer-events-none absolute inset-0 z-20 flex flex-col justify-between gap-2 p-3 max-md:p-2 md:pl-20',
            open &&
              'max-md:pointer-events-auto max-md:justify-start max-md:overflow-y-auto max-md:bg-background/95',
          )}
        >
          <div ref={top} className="flex shrink-0 flex-wrap items-start gap-2">
            <div
              data-hud-slot="top-left"
              className={cn(CLUSTER, 'max-md:flex-1 max-md:basis-0')}
            >
              {start}
            </div>
            <Button
              type="button"
              variant="outline"
              size="icon"
              aria-expanded={open}
              aria-label={t('shell.hud.menu')}
              onClick={() => setOpen((v) => !v)}
              className="pointer-events-auto ml-auto size-11 bg-card md:hidden"
            >
              {open ? (
                <XGlassIcon className="size-4" aria-hidden="true" />
              ) : (
                <MenuGlassIcon className="size-4" aria-hidden="true" />
              )}
            </Button>
            <div
              data-hud-slot="top-right"
              className={cn(
                CLUSTER,
                'ml-auto max-md:basis-full max-md:justify-end',
                folded,
              )}
            >
              {end}
            </div>
            <div
              ref={topCenter}
              data-hud-slot="top-center"
              className={cn(SLOT, 'basis-full justify-center', folded)}
            />
            <div
              ref={notice}
              data-hud-slot="notice"
              className={cn(
                SLOT,
                'max-h-[30dvh] basis-full justify-center overflow-y-auto *:max-w-full',
                folded,
              )}
            />
          </div>
          <div
            ref={bottom}
            className={cn('flex shrink-0 flex-wrap items-end gap-2', folded)}
          >
            <div
              ref={bottomLeft}
              data-hud-slot="bottom-left"
              className={SLOT}
            />
            <div
              ref={bottomCenter}
              data-hud-slot="bottom-center"
              className={cn(SLOT, 'mx-auto')}
            />
            <div
              ref={bottomRight}
              data-hud-slot="bottom-right"
              className={cn(SLOT, 'ml-auto justify-end')}
            />
          </div>
        </div>
      ) : null}
    </CanvasHudContext>
  )
}

// ref: 5047939d968f

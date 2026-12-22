import {
  useEffect,
  useLayoutEffect,
  useRef,
  type KeyboardEvent,
  type PointerEvent,
  type ReactNode,
} from 'react'
import { PinGlassIcon, XGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { useMediaQuery } from '@/hooks/useMediaQuery'
import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'
import {
  SHEET_KEY_STEP,
  SHEET_MAX_VIEWPORT,
  SHEET_DOCK_VAR,
  SHEET_MIN_WIDTH,
  SHEET_DOCK_QUERY,
  SHEET_WIDTH_VAR,
  clampSheetWidth,
  readSheetWidth,
  writeSheetWidth,
} from './sheetDock'
import { TruncatedText } from '@/components/ui/TruncatedText'

export interface DockEntry {
  key: string
  label: string
}

export interface DockProps {
  title: string
  entries: DockEntry[]
  activeKey: string
  onPick: (key: string) => void
  pinned: boolean
  canPin: boolean
  onTogglePin: () => void
  onClose: () => void
  // Closes one strip tab; the dock falls back to the next one.
  onCloseEntry?: (key: string) => void
  children: ReactNode
}

const EDITING =
  'input,textarea,select,[contenteditable=true],[role=dialog],[role=menu],[role=listbox],[aria-modal=true]'

// Right dock on desktop, 85vh bottom sheet under 768px. The width lives in a CSS
// variable written through a ref, so a drag never re-renders the tab bodies or the map.
export function ResourceDock({
  title,
  entries,
  activeKey,
  onPick,
  pinned,
  canPin,
  onTogglePin,
  onClose,
  onCloseEntry,
  children,
}: DockProps) {
  const t = useUntypedNamespaceT('canvas')
  const wide = useMediaQuery(SHEET_DOCK_QUERY)
  const modal = !wide
  const boxRef = useRef<HTMLElement>(null)
  const gripRef = useRef<HTMLDivElement>(null)
  const openerRef = useRef<HTMLElement | null>(null)
  const width = useRef(0)
  const dragging = useRef(false)
  const closeRef = useRef(onClose)
  useEffect(() => {
    closeRef.current = onClose
  })

  const apply = (next: number) => {
    width.current = next
    boxRef.current?.style.setProperty(SHEET_WIDTH_VAR, `${next}px`)
    // The shell pads the map by this, so the viewport shrinks without a React render.
    document.documentElement.style.setProperty(
      SHEET_DOCK_VAR,
      window.matchMedia?.(SHEET_DOCK_QUERY).matches ? `${next}px` : '0px',
    )
    const grip = gripRef.current
    if (!grip) return
    grip.setAttribute('aria-valuenow', String(next))
    grip.setAttribute(
      'aria-valuemax',
      String(clampSheetWidth(Number.MAX_SAFE_INTEGER, window.innerWidth)),
    )
  }

  useLayoutEffect(() => {
    apply(readSheetWidth())
    // The opener gets focus back on close, so a keyboard user keeps their place.
    openerRef.current = document.activeElement as HTMLElement | null
    boxRef.current?.focus({ preventScroll: true })
    const onResize = () =>
      apply(clampSheetWidth(width.current, window.innerWidth))
    window.addEventListener('resize', onResize)
    return () => {
      window.removeEventListener('resize', onResize)
      document.documentElement.style.removeProperty(SHEET_DOCK_VAR)
    }
  }, [])

  // Below md the sheet is modal: everything beside it is inert so focus cannot leave.
  useEffect(() => {
    if (!modal) return
    const box = boxRef.current
    const parent = box?.parentElement
    if (!box || !parent) return
    const muted: HTMLElement[] = []
    for (const el of Array.from(parent.children)) {
      if (el === box || !(el instanceof HTMLElement) || el.inert) continue
      el.inert = true
      muted.push(el)
    }
    return () => {
      for (const el of muted) el.inert = false
    }
  }, [modal])

  // Declared after the inert effect so its cleanup runs once the opener is no longer inert.
  useEffect(
    () => () => {
      const opener = openerRef.current
      if (opener && opener !== document.body && opener.isConnected)
        opener.focus({ preventScroll: true })
    },
    [],
  )

  useEffect(() => {
    const onKey = (e: globalThis.KeyboardEvent) => {
      if (e.key !== 'Escape' || e.defaultPrevented) return
      const guard = (e.target as HTMLElement | null)?.closest(EDITING)
      // The modal sheet itself matches aria-modal, so it must not block its own Escape.
      if (guard && guard !== boxRef.current) return
      closeRef.current()
    }
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
  }, [])

  const onGripDown = (e: PointerEvent<HTMLDivElement>) => {
    if (e.button !== 0) return
    e.currentTarget.setPointerCapture(e.pointerId)
    dragging.current = true
  }
  const onGripMove = (e: PointerEvent<HTMLDivElement>) => {
    if (!dragging.current) return
    apply(clampSheetWidth(window.innerWidth - e.clientX, window.innerWidth))
  }
  const onGripUp = () => {
    if (!dragging.current) return
    dragging.current = false
    writeSheetWidth(width.current)
  }
  const onGripKey = (e: KeyboardEvent<HTMLDivElement>) => {
    let next: number | undefined
    if (e.key === 'ArrowLeft') next = width.current + SHEET_KEY_STEP
    else if (e.key === 'ArrowRight') next = width.current - SHEET_KEY_STEP
    else if (e.key === 'Home') next = SHEET_MIN_WIDTH
    else if (e.key === 'End') next = window.innerWidth * SHEET_MAX_VIEWPORT
    if (next === undefined) return
    e.preventDefault()
    apply(clampSheetWidth(next, window.innerWidth))
    writeSheetWidth(width.current)
  }

  return (
    <aside
      ref={boxRef}
      tabIndex={-1}
      role={modal ? 'dialog' : undefined}
      aria-modal={modal ? true : undefined}
      aria-label={t('sheet.label', { name: title })}
      className="fixed z-50 flex min-w-0 flex-col border-border bg-card text-card-foreground shadow-xl outline-hidden max-md:inset-x-0 max-md:bottom-0 max-md:h-[85vh] max-md:rounded-t-2xl max-md:border-t md:top-14 md:right-3 md:bottom-3 md:w-[min(var(--sheet-w),calc(100vw-1.5rem))] md:rounded-2xl md:border md:shadow-2xl motion-safe:animate-in motion-safe:duration-200 max-md:motion-safe:slide-in-from-bottom md:motion-safe:slide-in-from-right"
    >
      <div
        ref={gripRef}
        role="separator"
        aria-orientation="vertical"
        aria-label={t('sheet.resize')}
        aria-valuemin={SHEET_MIN_WIDTH}
        tabIndex={0}
        onPointerDown={onGripDown}
        onPointerMove={onGripMove}
        onPointerUp={onGripUp}
        onPointerCancel={onGripUp}
        onKeyDown={onGripKey}
        className="absolute inset-y-0 -left-0.5 z-10 flex w-1 cursor-col-resize touch-none items-center justify-center outline-hidden transition-colors before:absolute before:inset-y-0 before:-inset-x-1.5 before:content-[''] hover:bg-tone-accent-solid/60 focus-visible:bg-tone-accent-solid max-md:hidden"
      >
        <span
          aria-hidden="true"
          className="pointer-events-none absolute top-1/2 -left-1 flex -translate-y-1/2 flex-col gap-1 rounded-full border border-border bg-card px-0.5 py-1.5 shadow-sm"
        >
          <span className="size-0.5 rounded-full bg-muted-foreground" />
          <span className="size-0.5 rounded-full bg-muted-foreground" />
          <span className="size-0.5 rounded-full bg-muted-foreground" />
        </span>
      </div>
      <div className="flex h-11 shrink-0 items-center gap-1 border-b border-border px-3">
        <TruncatedText
          as="h2"
          text={title}
          className="min-w-0 flex-1 truncate text-sm font-semibold"
        />
        <Button
          variant={pinned ? 'secondary' : 'ghost'}
          size="icon-sm"
          aria-pressed={pinned}
          aria-label={pinned ? t('sheet.unpin') : t('sheet.pin')}
          title={canPin || pinned ? undefined : t('sheet.pinFull')}
          disabled={!pinned && !canPin}
          onClick={onTogglePin}
        >
          <PinGlassIcon className="size-4" aria-hidden="true" />
        </Button>
        <Button
          variant="ghost"
          size="icon-sm"
          aria-label={t('sheet.close')}
          onClick={onClose}
        >
          <XGlassIcon className="size-4" aria-hidden="true" />
        </Button>
      </div>
      {entries.length > 1 || pinned ? (
        <div
          role="group"
          aria-label={t('sheet.stack')}
          className="flex shrink-0 gap-1 overflow-x-auto border-b border-border px-3 py-1.5 [scrollbar-width:none] [&::-webkit-scrollbar]:hidden"
        >
          {entries.map((entry) => (
            <span
              key={entry.key}
              className={cn(
                'inline-flex max-w-44 shrink-0 items-center rounded-md text-xs text-muted-foreground',
                entry.key === activeKey && 'bg-state-accent/10 text-foreground',
              )}
            >
              <button
                type="button"
                aria-current={entry.key === activeKey ? 'true' : undefined}
                onClick={() => onPick(entry.key)}
                className="min-w-0 truncate rounded-md py-1 pr-1 pl-2 outline-hidden max-md:min-h-11 hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring"
              >
                {entry.label}
              </button>
              <button
                type="button"
                aria-label={t('sheet.closeTab', { name: entry.label })}
                onClick={() => (onCloseEntry ?? closeRef.current)(entry.key)}
                className="inline-flex items-center justify-center rounded-md p-1 outline-hidden hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring max-md:min-h-11 max-md:min-w-11"
              >
                <XGlassIcon className="size-3" aria-hidden="true" />
              </button>
            </span>
          ))}
        </div>
      ) : null}
      <div className="flex min-h-0 min-w-0 flex-1 flex-col gap-3 overflow-x-hidden p-3">
        {children}
      </div>
    </aside>
  )
}

// ref: 7968bc85eef5

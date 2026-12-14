import * as React from 'react'
import { Dialog as SheetPrimitive } from '@base-ui/react/dialog'
import { useTranslation } from 'react-i18next'
import {
  Maximize2GlassIcon,
  MaximizeGlassIcon,
  MinimizeGlassIcon,
  ShrinkGlassIcon,
  XGlassIcon,
} from '@thesvg/ui-react'

import { cn } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import { SheetOverlay, SheetPortal } from '@/components/ui/sheet'
import {
  clampSheetWidth,
  readSheetWidth,
  registerChip,
  SHEET_CHIP_PITCH,
  SHEET_DEFAULT_W,
  SHEET_KEY_STEP,
  SHEET_KEY_STEP_LARGE,
  SHEET_MAX_W,
  SHEET_MIN_W,
  SHEET_RUBBER_BAND,
  SHEET_SWIPE_DISTANCE,
  SHEET_SWIPE_VELOCITY,
  SHEET_WIDE_W,
  SheetStateContext,
  useChipIndex,
  writeSheetWidth,
} from '@/components/ui/sheet-support'

// Minimize, expand, resize, swipe and the control plate live here so the base Sheet stays small; sheet.tsx loads this file on first use.
const SHEET_BASE =
  'fixed z-50 bg-popover ring-1 ring-foreground/12 shadow-dialog motion-sheet flex flex-col gap-4 bg-clip-padding text-sm text-foreground data-ending-style:opacity-0 data-starting-style:opacity-0 data-[dragging]:transition-none'

// Below sm a left or right sheet becomes a bottom sheet; from sm up it floats inset 12px.
const SHEET_SIDE: Record<'top' | 'right' | 'bottom' | 'left', string> = {
  bottom:
    'inset-x-0 bottom-0 h-auto max-h-[90dvh] overflow-y-auto pb-[env(safe-area-inset-bottom)] border-t data-ending-style:translate-y-[2.5rem] data-starting-style:translate-y-[2.5rem]',
  top: 'inset-x-0 top-0 h-auto border-b data-ending-style:translate-y-[-2.5rem] data-starting-style:translate-y-[-2.5rem]',
  left: 'inset-x-0 bottom-0 h-[88dvh] w-full translate-y-(--sheet-drag) [--sheet-drag:0px] overflow-hidden rounded-t-2xl ring-foreground/6 pb-[env(safe-area-inset-bottom)] data-ending-style:translate-y-full data-starting-style:translate-y-full sm:inset-y-3 sm:left-3 sm:right-auto sm:bottom-auto sm:h-[calc(100dvh-1.5rem)] sm:w-[calc(100%-1.5rem)] sm:max-w-(--glinr-sheet-w) sm:translate-y-0 sm:rounded-2xl sm:pb-0 sm:origin-left sm:data-ending-style:translate-x-[-1.5rem] sm:data-ending-style:translate-y-0 sm:data-ending-style:scale-[0.985] sm:data-starting-style:translate-x-[-2.5rem] sm:data-starting-style:translate-y-0 sm:data-starting-style:scale-[0.97]',
  right:
    'inset-x-0 bottom-0 h-[88dvh] w-full translate-y-(--sheet-drag) [--sheet-drag:0px] overflow-hidden rounded-t-2xl ring-foreground/6 pb-[env(safe-area-inset-bottom)] data-ending-style:translate-y-full data-starting-style:translate-y-full sm:inset-y-3 sm:right-3 sm:left-auto sm:bottom-auto sm:h-[calc(100dvh-1.5rem)] sm:w-[calc(100%-1.5rem)] sm:max-w-(--glinr-sheet-w) sm:translate-y-0 sm:rounded-2xl sm:pb-0 sm:origin-right sm:data-ending-style:translate-x-[1.5rem] sm:data-ending-style:translate-y-0 sm:data-ending-style:scale-[0.985] sm:data-starting-style:translate-x-[2.5rem] sm:data-starting-style:translate-y-0 sm:data-starting-style:scale-[0.97]',
}

// Expanded goes edge to edge from sm up: no gap, no curve, no width cap.
const SHEET_FULL =
  'sm:inset-0 sm:h-dvh sm:w-full sm:max-w-none sm:rounded-none sm:ring-0'

// A minimized sheet is the same popup shrunk to a chip, so its children stay mounted.
const SHEET_CHIP =
  'right-3 bottom-[calc(0.75rem+var(--sheet-chip-offset))] h-11 w-72 max-w-[calc(100%-1.5rem)] gap-0 overflow-hidden rounded-xl'

type PillButtonProps = React.ComponentProps<typeof Button> & { label: string }

function PillButton({ label, className, children, ...props }: PillButtonProps) {
  return (
    <Button
      variant="ghost"
      size="icon-sm"
      aria-label={label}
      title={label}
      className={cn('size-7 rounded-full hover:bg-foreground/10', className)}
      {...props}
    >
      {children}
    </Button>
  )
}

function RichSheetContent({
  className,
  children,
  side = 'right',
  showCloseButton = true,
  sizeKey,
  style,
  ...props
}: SheetPrimitive.Popup.Props & {
  side?: 'top' | 'right' | 'bottom' | 'left'
  showCloseButton?: boolean
  // Keys the persisted width; defaults to the SheetTitle text.
  sizeKey?: string
}) {
  const { t } = useTranslation('common')
  const { minimized, setMinimized } = React.useContext(SheetStateContext)
  const id = React.useId()
  const popupRef = React.useRef<HTMLDivElement>(null)
  const closeRef = React.useRef<HTMLButtonElement>(null)
  const restoreFocus = React.useRef(false)
  const resize = React.useRef<{ x: number; w: number } | null>(null)
  const swipe = React.useRef<{
    y: number
    lastY: number
    lastT: number
    v: number
  } | null>(null)
  const widthRef = React.useRef<number | null>(null)
  const [width, setWidth] = React.useState<number | null>(null)
  const [expanded, setExpanded] = React.useState(false)
  const [storeKey, setStoreKey] = React.useState(sizeKey ?? '')
  const [title, setTitle] = React.useState('')
  const [dragY, setDragY] = React.useState<number | null>(null)
  const chipIndex = useChipIndex(id)
  const resizable = side === 'left' || side === 'right'

  React.useLayoutEffect(() => {
    if (!resizable) return
    const key =
      sizeKey ??
      popupRef.current
        ?.querySelector('[data-slot="sheet-title"]')
        ?.textContent?.trim() ??
      ''
    setStoreKey(key)
    const saved = key ? readSheetWidth(key) : null
    if (saved !== null) {
      const clamped = clampSheetWidth(saved, window.innerWidth)
      widthRef.current = clamped
      setWidth(clamped)
    }
  }, [resizable, sizeKey])

  React.useEffect(() => {
    if (!minimized) return undefined
    return registerChip(id)
  }, [minimized, id])

  React.useEffect(() => {
    if (!minimized && restoreFocus.current) {
      restoreFocus.current = false
      popupRef.current?.focus()
    }
  }, [minimized])

  const minimize = () => {
    setTitle(
      popupRef.current
        ?.querySelector('[data-slot="sheet-title"]')
        ?.textContent?.trim() ?? '',
    )
    setMinimized(true)
  }
  const restore = () => {
    restoreFocus.current = true
    setMinimized(false)
  }

  const commitWidth = (next: number | null) => {
    widthRef.current = next
    setWidth(next)
    if (storeKey) writeSheetWidth(storeKey, next)
  }
  const growsLeft = side === 'right'
  const effective = expanded ? SHEET_WIDE_W : (width ?? SHEET_DEFAULT_W)

  const onResizeDown = (e: React.PointerEvent<HTMLDivElement>) => {
    const el = popupRef.current
    if (!el) return
    e.preventDefault()
    e.currentTarget.setPointerCapture(e.pointerId)
    resize.current = { x: e.clientX, w: el.offsetWidth }
  }
  const onResizeMove = (e: React.PointerEvent<HTMLDivElement>) => {
    const r = resize.current
    if (!r) return
    const dx = e.clientX - r.x
    const next = clampSheetWidth(
      r.w + (growsLeft ? -dx : dx),
      window.innerWidth,
    )
    setExpanded(false)
    widthRef.current = next
    setWidth(next)
  }
  const onResizeUp = (e: React.PointerEvent<HTMLDivElement>) => {
    if (!resize.current) return
    resize.current = null
    e.currentTarget.releasePointerCapture(e.pointerId)
    if (storeKey && widthRef.current !== null)
      writeSheetWidth(storeKey, widthRef.current)
  }
  const onResizeKey = (e: React.KeyboardEvent<HTMLDivElement>) => {
    if (e.key !== 'ArrowLeft' && e.key !== 'ArrowRight') return
    e.preventDefault()
    const step = e.shiftKey ? SHEET_KEY_STEP_LARGE : SHEET_KEY_STEP
    const wider = (e.key === 'ArrowLeft') === growsLeft
    setExpanded(false)
    commitWidth(
      clampSheetWidth(effective + (wider ? step : -step), window.innerWidth),
    )
  }
  const resetWidth = () => {
    setExpanded(false)
    commitWidth(null)
  }

  const onSwipeDown = (e: React.PointerEvent<HTMLDivElement>) => {
    e.currentTarget.setPointerCapture(e.pointerId)
    swipe.current = { y: e.clientY, lastY: e.clientY, lastT: e.timeStamp, v: 0 }
    setDragY(0)
  }
  const onSwipeMove = (e: React.PointerEvent<HTMLDivElement>) => {
    const s = swipe.current
    if (!s) return
    const dy = e.clientY - s.y
    const dt = Math.max(1, e.timeStamp - s.lastT)
    s.v = (e.clientY - s.lastY) / dt
    s.lastY = e.clientY
    s.lastT = e.timeStamp
    setDragY(dy >= 0 ? dy : dy * SHEET_RUBBER_BAND)
  }
  const onSwipeUp = (e: React.PointerEvent<HTMLDivElement>) => {
    const s = swipe.current
    if (!s) return
    swipe.current = null
    e.currentTarget.releasePointerCapture(e.pointerId)
    const dy = e.clientY - s.y
    if (dy > SHEET_SWIPE_DISTANCE || (dy > 0 && s.v > SHEET_SWIPE_VELOCITY)) {
      closeRef.current?.click()
    }
    setDragY(null)
  }

  const vars: Record<string, string> = {}
  if (resizable && (expanded || width !== null))
    vars['--glinr-sheet-w'] =
      `${clampSheetWidth(effective, typeof window === 'undefined' ? SHEET_MAX_W : window.innerWidth)}px`
  if (minimized)
    vars['--sheet-chip-offset'] =
      `${Math.max(0, chipIndex) * SHEET_CHIP_PITCH}px`
  if (dragY !== null) vars['--sheet-drag'] = `${dragY}px`
  const popupStyle = {
    ...(typeof style === 'object' ? style : {}),
    ...vars,
  }

  return (
    <SheetPortal>
      <SheetOverlay
        className={cn(minimized && 'pointer-events-none opacity-0!')}
      />
      <SheetPrimitive.Popup
        ref={popupRef}
        data-slot="sheet-content"
        data-side={side}
        data-minimized={minimized ? '' : undefined}
        data-expanded={expanded ? '' : undefined}
        data-dragging={dragY !== null ? '' : undefined}
        className={
          minimized
            ? cn(SHEET_BASE, SHEET_CHIP)
            : cn(
                SHEET_BASE,
                SHEET_SIDE[side],
                className,
                expanded && SHEET_FULL,
              )
        }
        style={popupStyle}
        {...props}
      >
        <div className={minimized ? 'hidden' : 'contents'}>{children}</div>
        {minimized && (
          <div className="flex h-11 items-center gap-1 pr-1.5 pl-3">
            <button
              type="button"
              onClick={restore}
              className="min-w-0 flex-1 truncate rounded-md text-left text-sm font-medium text-foreground outline-none focus-visible:ring-2 focus-visible:ring-(--glinr-accent-ring)"
            >
              {title}
            </button>
            <PillButton label={t('sheet.restore')} onClick={restore}>
              <MaximizeGlassIcon size="1.2em" />
            </PillButton>
            <SheetPrimitive.Close
              render={<PillButton label={t('sheet.close')} />}
            >
              <XGlassIcon size="1.2em" />
            </SheetPrimitive.Close>
          </div>
        )}
        {!minimized && resizable && (
          <div
            role="separator"
            aria-orientation="vertical"
            aria-label={t('sheet.resize')}
            aria-valuemin={SHEET_MIN_W}
            aria-valuemax={SHEET_MAX_W}
            aria-valuenow={effective}
            tabIndex={0}
            title={t('sheet.resize')}
            onPointerDown={onResizeDown}
            onPointerMove={onResizeMove}
            onPointerUp={onResizeUp}
            onPointerCancel={onResizeUp}
            onKeyDown={onResizeKey}
            onDoubleClick={resetWidth}
            className={cn(
              'absolute inset-y-0 z-20 hidden w-2 cursor-col-resize touch-none outline-none hover:bg-foreground/8 focus-visible:bg-foreground/12 sm:block',
              growsLeft ? 'left-0' : 'right-0',
            )}
          />
        )}
        {!minimized && showCloseButton && resizable && (
          <div
            aria-hidden
            title={t('sheet.swipe')}
            onPointerDown={onSwipeDown}
            onPointerMove={onSwipeMove}
            onPointerUp={onSwipeUp}
            onPointerCancel={onSwipeUp}
            className="absolute inset-x-0 top-0 z-20 flex h-6 touch-none items-start justify-center pt-2 sm:hidden"
          >
            <span className="h-1 w-9 rounded-full bg-foreground/20" />
          </div>
        )}
        {!minimized && showCloseButton && (
          <div
            data-slot="sheet-controls"
            className={cn(
              'absolute top-3 right-3 z-30 flex items-center gap-0.5 rounded-full bg-foreground/6 p-0.5',
              !expanded && 'sm:hidden',
            )}
          >
            <PillButton label={t('sheet.minimize')} onClick={minimize}>
              <MinimizeGlassIcon size="1.2em" />
            </PillButton>
            {resizable && (
              <PillButton
                label={expanded ? t('sheet.shrink') : t('sheet.expand')}
                aria-pressed={expanded}
                onClick={() => setExpanded((v) => !v)}
                className="max-sm:hidden"
              >
                {expanded ? (
                  <ShrinkGlassIcon size="1.2em" />
                ) : (
                  <Maximize2GlassIcon size="1.2em" />
                )}
              </PillButton>
            )}
            <SheetPrimitive.Close
              data-slot="sheet-close"
              ref={closeRef}
              render={
                <PillButton
                  label={t('sheet.close')}
                  className="pointer-fine:w-auto pointer-fine:gap-1.5 pointer-fine:px-1.5"
                />
              }
            >
              <XGlassIcon size="1.2em" />
              <kbd className="hidden text-[0.625rem] leading-none font-medium text-muted-foreground pointer-fine:inline">
                {t('sheet.esc')}
              </kbd>
            </SheetPrimitive.Close>
          </div>
        )}
      </SheetPrimitive.Popup>
      {!minimized && showCloseButton && !expanded && (
        <div
          data-slot="sheet-plate"
          style={popupStyle}
          className={cn(
            'sheet-plate fixed top-6 z-49 flex h-12 w-36 items-center gap-0.5 bg-muted shadow-dialog max-sm:hidden',
            side === 'left'
              ? 'left-[calc(0.75rem_+_min(100vw_-_1.5rem,var(--glinr-sheet-w))_-_1rem)] justify-end rounded-r-2xl pr-3 pl-5 origin-left'
              : 'right-[calc(0.75rem_+_min(100vw_-_1.5rem,var(--glinr-sheet-w))_-_1rem)] justify-start rounded-l-2xl pr-5 pl-3 origin-right',
          )}
        >
          <PillButton label={t('sheet.minimize')} onClick={minimize}>
            <MinimizeGlassIcon size="1.2em" />
          </PillButton>
          {resizable && (
            <PillButton
              label={expanded ? t('sheet.shrink') : t('sheet.expand')}
              aria-pressed={expanded}
              onClick={() => setExpanded((v) => !v)}
              className="max-sm:hidden"
            >
              {expanded ? (
                <ShrinkGlassIcon size="1.2em" />
              ) : (
                <Maximize2GlassIcon size="1.2em" />
              )}
            </PillButton>
          )}
          <SheetPrimitive.Close
            render={
              <PillButton
                label={t('sheet.close')}
                className="pointer-fine:w-auto pointer-fine:gap-1.5 pointer-fine:px-1.5"
              />
            }
          >
            <XGlassIcon size="1.2em" />
            <kbd className="hidden text-[0.625rem] leading-none font-medium text-muted-foreground pointer-fine:inline">
              {t('sheet.esc')}
            </kbd>
          </SheetPrimitive.Close>
        </div>
      )}
    </SheetPortal>
  )
}

export default RichSheetContent

// ref: 757fff434931

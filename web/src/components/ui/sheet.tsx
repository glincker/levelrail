import '@/styles/material.css'
import * as React from 'react'
import { Dialog as SheetPrimitive } from '@base-ui/react/dialog'
import { XGlassIcon } from '@thesvg/ui-react'
import { CornerButton, CornerTab } from '@/components/ui/corner-tab'
import { useTranslation } from 'react-i18next'

import { cn } from '@/lib/utils'
import { nativeButtonFromRender } from '@/lib/nativeButton'
import { SheetStateContext } from '@/components/ui/sheet-support'

function SheetTrigger({ ...props }: SheetPrimitive.Trigger.Props) {
  return (
    <SheetPrimitive.Trigger
      data-slot="sheet-trigger"
      {...props}
      nativeButton={nativeButtonFromRender(props.render, props.nativeButton)}
    />
  )
}

function SheetClose({ ...props }: SheetPrimitive.Close.Props) {
  return (
    <SheetPrimitive.Close
      data-slot="sheet-close"
      {...props}
      nativeButton={nativeButtonFromRender(props.render, props.nativeButton)}
    />
  )
}

function SheetPortal({ ...props }: SheetPrimitive.Portal.Props) {
  return <SheetPrimitive.Portal data-slot="sheet-portal" {...props} />
}

function SheetOverlay({ className, ...props }: SheetPrimitive.Backdrop.Props) {
  return (
    <SheetPrimitive.Backdrop
      data-slot="sheet-overlay"
      className={cn(
        'motion-scrim fixed inset-0 z-50 bg-black/45 supports-[backdrop-filter]:backdrop-blur-[3px] data-ending-style:opacity-0 data-starting-style:opacity-0',
        className,
      )}
      {...props}
    />
  )
}

function Sheet({
  open,
  onOpenChange,
  modal,
  disablePointerDismissal,
  ...props
}: SheetPrimitive.Root.Props) {
  const [minimizedRaw, setMinimized] = React.useState(false)
  const minimized = minimizedRaw && open !== false
  const handleOpenChange: SheetPrimitive.Root.Props['onOpenChange'] = (
    next,
    details,
  ) => {
    if (!next) setMinimized(false)
    onOpenChange?.(next, details)
  }
  const state = React.useMemo(() => ({ minimized, setMinimized }), [minimized])
  // A minimized sheet must not trap focus, lock scroll or close on page clicks.
  return (
    <SheetStateContext.Provider value={state}>
      <SheetPrimitive.Root
        data-slot="sheet"
        open={open}
        onOpenChange={handleOpenChange}
        modal={minimized ? false : modal}
        disablePointerDismissal={minimized || disablePointerDismissal}
        {...props}
      />
    </SheetStateContext.Provider>
  )
}

export const SHEET_BASE =
  'fixed z-50 menu-surface motion-sheet flex flex-col gap-4 bg-clip-padding text-sm text-foreground data-ending-style:opacity-0 data-starting-style:opacity-0 data-[dragging]:transition-none'

// Below sm a left or right sheet becomes a bottom sheet; from sm up it floats inset 12px.
export const SHEET_SIDE: Record<'top' | 'right' | 'bottom' | 'left', string> = {
  bottom:
    'inset-x-0 bottom-0 h-auto max-h-[90dvh] overflow-y-auto pb-[env(safe-area-inset-bottom)] border-t data-ending-style:translate-y-[2.5rem] data-starting-style:translate-y-[2.5rem]',
  top: 'inset-x-0 top-0 h-auto border-b data-ending-style:translate-y-[-2.5rem] data-starting-style:translate-y-[-2.5rem]',
  left: 'inset-x-0 bottom-0 h-[88dvh] w-full translate-y-(--sheet-drag) [--sheet-drag:0px] overflow-hidden rounded-t-2xl ring-foreground/6 pb-[env(safe-area-inset-bottom)] data-ending-style:translate-y-full data-starting-style:translate-y-full sm:inset-y-3 sm:left-3 sm:right-auto sm:bottom-auto sm:h-[calc(100dvh-1.5rem)] sm:w-[calc(100%-1.5rem)] sm:max-w-(--glinr-sheet-w) sm:translate-y-0 sm:rounded-2xl sm:pb-0 sm:origin-left sm:data-ending-style:translate-x-[-1.5rem] sm:data-ending-style:translate-y-0 sm:data-ending-style:scale-[0.985] sm:data-starting-style:translate-x-[-2.5rem] sm:data-starting-style:translate-y-0 sm:data-starting-style:scale-[0.97]',
  right:
    'inset-x-0 bottom-0 h-[88dvh] w-full translate-y-(--sheet-drag) [--sheet-drag:0px] overflow-hidden rounded-t-2xl ring-foreground/6 pb-[env(safe-area-inset-bottom)] data-ending-style:translate-y-full data-starting-style:translate-y-full sm:inset-y-3 sm:right-3 sm:left-auto sm:bottom-auto sm:h-[calc(100dvh-1.5rem)] sm:w-[calc(100%-1.5rem)] sm:max-w-(--glinr-sheet-w) sm:translate-y-0 sm:rounded-2xl sm:pb-0 sm:origin-right sm:data-ending-style:translate-x-[1.5rem] sm:data-ending-style:translate-y-0 sm:data-ending-style:scale-[0.985] sm:data-starting-style:translate-x-[2.5rem] sm:data-starting-style:translate-y-0 sm:data-starting-style:scale-[0.97]',
}

type SheetContentProps = SheetPrimitive.Popup.Props & {
  side?: 'top' | 'right' | 'bottom' | 'left'
  showCloseButton?: boolean
  // Keys the persisted width; defaults to the SheetTitle text.
  sizeKey?: string
}
type RichComponent = React.ComponentType<SheetContentProps>

// The control code (minimize, expand, resize, plate) loads on first use; until then the plain panel shows the content at once.
let Rich: RichComponent | null = null
export const loadRich = () =>
  import('@/components/ui/sheet-rich').then((m) => {
    Rich = m.default
  })
if (typeof window !== 'undefined')
  window.setTimeout(() => void loadRich(), 2000)

function SheetContent({
  className,
  children,
  side = 'right',
  showCloseButton: _showCloseButton,
  sizeKey: _sizeKey,
  ...props
}: SheetContentProps) {
  const { t } = useTranslation('common')
  const [, rerender] = React.useReducer((n: number) => n + 1, 0)
  React.useEffect(() => {
    if (!Rich) void loadRich().then(rerender)
  }, [])
  if (Rich) {
    const Loaded = Rich
    return (
      <Loaded
        className={className}
        side={side}
        showCloseButton={_showCloseButton}
        sizeKey={_sizeKey}
        {...props}
      >
        {children}
      </Loaded>
    )
  }
  return (
    <SheetPortal>
      <SheetOverlay />
      <SheetPrimitive.Popup
        data-slot="sheet-content"
        data-side={side}
        className={cn(SHEET_BASE, SHEET_SIDE[side], className)}
        {...props}
      >
        {children}
        {_showCloseButton !== false && (
          <CornerTab fade className="rounded-se-[inherit]">
            <SheetPrimitive.Close
              aria-label={t('sheet.close')}
              render={<CornerButton data-tab="close" />}
            >
              <XGlassIcon size="1.2em" />
            </SheetPrimitive.Close>
          </CornerTab>
        )}
      </SheetPrimitive.Popup>
    </SheetPortal>
  )
}

function SheetHeader({ className, ...props }: React.ComponentProps<'div'>) {
  return (
    <div
      data-slot="sheet-header"
      className={cn('flex flex-col gap-1.5 p-4 pr-28 sm:pr-36', className)}
      {...props}
    />
  )
}

// Scroll area for a pinned header: a faint shadow shows only while content is scrolled under it.
function SheetBody({
  className,
  children,
  ...props
}: React.ComponentProps<'div'>) {
  const scrollRef = React.useRef<HTMLDivElement>(null)
  const sentinelRef = React.useRef<HTMLDivElement>(null)
  const [scrolled, setScrolled] = React.useState(false)
  React.useEffect(() => {
    const root = scrollRef.current
    const sentinel = sentinelRef.current
    if (!root || !sentinel || typeof IntersectionObserver === 'undefined')
      return undefined
    const io = new IntersectionObserver(
      (entries) => setScrolled(entries.some((e) => !e.isIntersecting)),
      { root },
    )
    io.observe(sentinel)
    return () => io.disconnect()
  }, [])
  return (
    <div className="relative flex min-h-0 flex-1 flex-col">
      <div
        aria-hidden
        data-scrolled={scrolled}
        className="pointer-events-none absolute inset-x-0 top-0 z-10 h-px opacity-0 shadow-[0_1px_10px_0_rgb(0_0_0/0.22)] transition-opacity duration-150 data-[scrolled=true]:opacity-100 motion-reduce:transition-none"
      />
      <div
        ref={scrollRef}
        data-slot="sheet-body"
        className={cn('min-h-0 flex-1 overflow-y-auto', className)}
        {...props}
      >
        <div ref={sentinelRef} aria-hidden className="-mb-px h-px shrink-0" />
        {children}
      </div>
    </div>
  )
}

function SheetFooter({ className, ...props }: React.ComponentProps<'div'>) {
  return (
    <div
      data-slot="sheet-footer"
      className={cn(
        'sticky bottom-0 mt-auto flex flex-col-reverse gap-2 border-t border-foreground/10 bg-(--menu-solid,var(--color-popover)) bg-linear-to-b from-foreground/3 to-foreground/3 p-4 sm:flex-row sm:justify-end',
        className,
      )}
      {...props}
    />
  )
}

function SheetTitle({ className, ...props }: SheetPrimitive.Title.Props) {
  return (
    <SheetPrimitive.Title
      data-slot="sheet-title"
      className={cn(
        'text-base leading-snug font-semibold text-foreground',
        className,
      )}
      {...props}
    />
  )
}

function SheetDescription({
  className,
  ...props
}: SheetPrimitive.Description.Props) {
  return (
    <SheetPrimitive.Description
      data-slot="sheet-description"
      className={cn('text-sm text-muted-foreground', className)}
      {...props}
    />
  )
}

export {
  Sheet,
  SheetTrigger,
  SheetClose,
  SheetPortal,
  SheetOverlay,
  SheetContent,
  SheetHeader,
  SheetBody,
  SheetFooter,
  SheetTitle,
  SheetDescription,
}

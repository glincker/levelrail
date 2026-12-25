import * as React from 'react'
import { createPortal } from 'react-dom'
import { Dialog as ModalPrimitive } from '@base-ui/react/dialog'
import { useTranslation } from 'react-i18next'
import {
  Maximize2GlassIcon,
  ShrinkGlassIcon,
  XGlassIcon,
} from '@thesvg/ui-react'

import '@/styles/material.css'
import { cn } from '@/lib/utils'
import { CornerButton, CornerTab } from '@/components/ui/corner-tab'
import {
  Dialog,
  DialogDescription,
  DialogHeader,
  DialogOverlay,
  DialogPortal,
  DialogTitle,
} from '@/components/ui/dialog'

export type ModalShellSize = 'sm' | 'md' | 'lg' | 'xl'

// md 640px, lg 800px, xl 960px; always inset 1rem from the viewport edge below sm.
export const MODAL_SIZE: Record<ModalShellSize, string> = {
  sm: 'max-w-md',
  md: 'max-w-160',
  lg: 'max-w-200',
  xl: 'max-w-240',
}
const MODAL_EXPANDED = 'max-w-[calc(100vw-3rem)] sm:h-[calc(100dvh-3rem)]'

export type ModalShellProps = {
  open?: boolean
  onOpenChange?: (open: boolean) => void
  /** A DialogTrigger rendered in place, so focus returns to it. */
  trigger?: React.ReactNode
  /** Ignore outside presses and focus loss, so typed input is not dropped. */
  keepOpenOnOutsidePress?: boolean
  size?: ModalShellSize
  /** Show the expand control. Defaults to the large sizes, where more room helps. */
  expandable?: boolean
  /** Omit when the body renders a ModalHeader instead. */
  title?: React.ReactNode
  subtitle?: React.ReactNode
  /** Leading logo or mark beside the title. */
  logo?: React.ReactNode
  /** Extra controls in the header, left of the window controls. */
  actions?: React.ReactNode
  /** Left column from md up; stacks above the main column below md. */
  aside?: React.ReactNode
  /** Sticky footer, usually the action buttons, right aligned. */
  footer?: React.ReactNode
  /** Sticky footer, left side: a lock note or live status. */
  footerStatus?: React.ReactNode
  finalFocus?: React.RefObject<HTMLElement | null>
  /** Defaults to the first tabbable, which is a window control. */
  initialFocus?: React.RefObject<HTMLElement | null>
  /** Focus the first control of the body (then the footer) instead of a window control. */
  focusBody?: boolean
  className?: string
  bodyClassName?: string
  children: React.ReactNode
}

type FooterCtx = {
  statusEl: HTMLElement | null
  actionsEl: HTMLElement | null
  setUsed: (v: boolean) => void
  headerEl: HTMLElement | null
}
const ModalFooterContext = React.createContext<FooterCtx | null>(null)

/** Renders its children in the shell's sticky footer; inline when used outside a ModalShell, so forms keep working in both. */
export function ModalFooter({
  status,
  children,
}: {
  status?: React.ReactNode
  children: React.ReactNode
}) {
  const ctx = React.useContext(ModalFooterContext)
  const markerRef = React.useRef<HTMLSpanElement>(null)
  const actionsRef = React.useRef<HTMLDivElement>(null)
  const formId = React.useId()
  // The portal leaves the form's DOM, so submit buttons need an explicit owner.
  React.useLayoutEffect(() => {
    const form = markerRef.current?.closest('form')
    if (!form) return
    actionsRef.current
      ?.querySelectorAll('[type="submit"]:not([form])')
      .forEach((el) => {
        if (!form.id) form.id = formId
        el.setAttribute('form', form.id)
      })
  })
  const setUsed = ctx?.setUsed
  React.useLayoutEffect(() => {
    setUsed?.(true)
    return () => setUsed?.(false)
  }, [setUsed])
  if (!ctx) {
    return (
      <div className="flex flex-wrap items-center gap-2">
        {children}
        {status}
      </div>
    )
  }
  return (
    <>
      {ctx.statusEl && status ? createPortal(status, ctx.statusEl) : null}
      <span ref={markerRef} hidden />
      {ctx.actionsEl
        ? createPortal(
            <div ref={actionsRef} className="contents">
              {children}
            </div>,
            ctx.actionsEl,
          )
        : null}
    </>
  )
}

/** Puts a DialogTitle and DialogDescription from the body into the shell header. */
export function ModalHeader({ children }: { children?: React.ReactNode }) {
  const ctx = React.useContext(ModalFooterContext)
  if (!ctx) return <DialogHeader>{children}</DialogHeader>
  return ctx.headerEl ? createPortal(children, ctx.headerEl) : null
}

// Same control plate as the sheets. Minimize is sheet only: a modal blocks the page, so a docked chip would contradict that.
function ModalControls({
  expandable,
  expanded,
  onToggle,
}: {
  expandable: boolean
  expanded: boolean
  onToggle: () => void
}) {
  const { t } = useTranslation('common')
  const expandLabel = expanded
    ? t('sheet.shrink', { defaultValue: 'Shrink' })
    : t('sheet.expand', { defaultValue: 'Expand' })
  const closeLabel = t('sheet.close', { defaultValue: 'Close' })
  return (
    <CornerTab data-slot="modal-controls">
      {expandable ? (
        <CornerButton
          aria-label={expandLabel}
          title={expandLabel}
          aria-pressed={expanded}
          onClick={onToggle}
          className="max-sm:hidden"
        >
          {expanded ? (
            <ShrinkGlassIcon size="1.2em" />
          ) : (
            <Maximize2GlassIcon size="1.2em" />
          )}
        </CornerButton>
      ) : null}
      <ModalPrimitive.Close
        data-slot="modal-close"
        render={
          <CornerButton
            data-tab="close"
            aria-label={closeLabel}
            title={closeLabel}
          />
        }
      >
        <XGlassIcon size="1.2em" />
        <kbd
          aria-hidden="true"
          className="hidden text-xs leading-none font-medium opacity-70 pointer-fine:inline"
        >
          {t('sheet.esc', { defaultValue: 'esc' })}
        </kbd>
      </ModalPrimitive.Close>
    </CornerTab>
  )
}

const FADE =
  'pointer-events-none absolute inset-x-0 z-10 h-5 from-black/25 to-transparent opacity-0 transition-opacity duration-150 data-[on=true]:opacity-100 motion-reduce:transition-none'

// Fade edges show only while content is scrolled under the header or above the footer.
function ScrollBody({
  className,
  children,
}: {
  className?: string
  children: React.ReactNode
}) {
  const rootRef = React.useRef<HTMLDivElement>(null)
  const topRef = React.useRef<HTMLDivElement>(null)
  const bottomRef = React.useRef<HTMLDivElement>(null)
  const [top, setTop] = React.useState(false)
  const [bottom, setBottom] = React.useState(false)
  React.useEffect(() => {
    const root = rootRef.current
    const a = topRef.current
    const b = bottomRef.current
    if (!root || !a || !b || typeof IntersectionObserver === 'undefined')
      return undefined
    const io = new IntersectionObserver(
      (entries) => {
        for (const e of entries) {
          if (e.target === a) setTop(!e.isIntersecting)
          else setBottom(!e.isIntersecting)
        }
      },
      { root },
    )
    io.observe(a)
    io.observe(b)
    return () => io.disconnect()
  }, [])
  return (
    <div className="relative flex min-h-0 flex-1 flex-col">
      <div
        aria-hidden
        data-on={top}
        className={cn(FADE, 'top-0 bg-linear-to-b')}
      />
      <div
        ref={rootRef}
        data-slot="modal-body"
        className={cn(
          'me-0.5 min-h-0 flex-1 overflow-y-auto [&::-webkit-scrollbar-track]:my-2',
          className,
        )}
      >
        <div ref={topRef} aria-hidden className="-mb-px h-px shrink-0" />
        {children}
        <div ref={bottomRef} aria-hidden className="-mt-px h-px shrink-0" />
      </div>
      <div
        aria-hidden
        data-on={bottom}
        className={cn(FADE, 'bottom-0 bg-linear-to-t')}
      />
    </div>
  )
}

const TABBABLE =
  'input:not([disabled]):not([type="hidden"]), textarea:not([disabled]), select:not([disabled]), button:not([disabled]), a[href], [tabindex]:not([tabindex="-1"])'

// Surface is the shared menu-surface glass (popovers, menus), so modals, sheets and menus read as one material.
function ModalShell({
  open,
  onOpenChange,
  trigger,
  keepOpenOnOutsidePress,
  size = 'lg',
  expandable = size === 'lg' || size === 'xl',
  title,
  subtitle,
  logo,
  actions,
  aside,
  footer,
  footerStatus,
  finalFocus,
  initialFocus,
  focusBody,
  className,
  bodyClassName,
  children,
}: ModalShellProps) {
  const [expanded, setExpanded] = React.useState(false)
  const [statusEl, setStatusEl] = React.useState<HTMLElement | null>(null)
  const [actionsEl, setActionsEl] = React.useState<HTMLElement | null>(null)
  const [used, setUsed] = React.useState(false)
  const [headerEl, setHeaderEl] = React.useState<HTMLElement | null>(null)
  const footerCtx = React.useMemo(
    () => ({ statusEl, actionsEl, setUsed, headerEl }),
    [statusEl, actionsEl, headerEl],
  )
  const popupRef = React.useRef<HTMLDivElement>(null)
  const firstInBody = () =>
    popupRef.current
      ?.querySelector('[data-slot="modal-main"]')
      ?.querySelector<HTMLElement>(TABBABLE) ??
    popupRef.current
      ?.querySelector('[data-slot="modal-footer"]')
      ?.querySelector<HTMLElement>(TABBABLE) ??
    true
  const handleOpenChange = (
    next: boolean,
    details: ModalPrimitive.Root.ChangeEventDetails,
  ) => {
    if (
      !next &&
      keepOpenOnOutsidePress &&
      (details.reason === 'outside-press' || details.reason === 'focus-out')
    ) {
      details.cancel()
      return
    }
    if (!next) setExpanded(false)
    onOpenChange?.(next)
  }
  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      {trigger}
      <DialogPortal>
        <DialogOverlay className="bg-black/45 supports-[backdrop-filter]:backdrop-blur-[3px]" />
        <ModalPrimitive.Popup
          ref={popupRef}
          data-slot="modal-shell"
          data-size={size}
          data-expanded={expanded ? '' : undefined}
          finalFocus={finalFocus}
          initialFocus={focusBody ? firstInBody : initialFocus}
          className={cn(
            'menu-surface motion-overlay motion-depth fixed top-1/2 left-1/2 z-50 flex max-h-[calc(100dvh-2rem)] w-[calc(100vw-2rem)] -translate-x-1/2 -translate-y-1/2 flex-col overflow-hidden rounded-2xl bg-clip-padding text-sm text-foreground outline-none motion-reduce:duration-0',
            expanded ? MODAL_EXPANDED : MODAL_SIZE[size],
            className,
          )}
        >
          {/* Same slot name as DialogContent, so callers can find the content of either. */}
          <div data-slot="dialog-content" className="contents">
            <ModalControls
              expandable={expandable}
              expanded={expanded}
              onToggle={() => setExpanded((v) => !v)}
            />
            <div
              data-slot="modal-header"
              className={cn(
                'flex shrink-0 items-start gap-3 border-b border-foreground/8 p-4 pr-28',
                expandable && 'sm:pr-36',
              )}
            >
              {logo ? <div className="shrink-0">{logo}</div> : null}
              <div
                ref={setHeaderEl}
                className="flex min-w-0 flex-1 flex-col gap-1"
              >
                {title ? <DialogTitle>{title}</DialogTitle> : null}
                {subtitle ? (
                  <DialogDescription>{subtitle}</DialogDescription>
                ) : null}
              </div>
              {actions ? (
                <div className="flex shrink-0 items-center gap-2">
                  {actions}
                </div>
              ) : null}
            </div>
            <ModalFooterContext.Provider value={footerCtx}>
              <ScrollBody className={bodyClassName}>
                <div
                  className={cn(
                    'p-4',
                    aside &&
                      'grid gap-4 md:grid-cols-[minmax(0,18rem)_minmax(0,1fr)] lg:gap-6',
                  )}
                >
                  {aside ? (
                    <aside
                      data-slot="modal-aside"
                      className="min-w-0 space-y-3"
                    >
                      {aside}
                    </aside>
                  ) : null}
                  <div data-slot="modal-main" className="min-w-0">
                    {children}
                  </div>
                </div>
              </ScrollBody>
            </ModalFooterContext.Provider>
            <div
              data-slot="modal-footer"
              hidden={!(used || footer || footerStatus)}
              className="flex shrink-0 flex-wrap items-center justify-between gap-x-3 gap-y-2 border-t border-foreground/10 bg-(--menu-solid) bg-linear-to-b from-foreground/3 to-foreground/3 px-4 py-3 [&[hidden]]:hidden"
            >
              <div
                ref={setStatusEl}
                className="min-w-0 text-sm text-muted-foreground"
              >
                {footerStatus}
              </div>
              <div
                ref={setActionsEl}
                className="ml-auto flex flex-wrap items-center justify-end gap-2"
              >
                {footer}
              </div>
            </div>
          </div>
        </ModalPrimitive.Popup>
      </DialogPortal>
    </Dialog>
  )
}

export { ModalShell }

// ref: 2e5f194b28f5

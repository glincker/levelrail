import '@/styles/material.css'
import * as React from 'react'
import { useTranslation } from 'react-i18next'
import { Toast as ToastPrimitive } from '@base-ui/react/toast'

import { cn } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import { useIsDemo } from '@/hooks/useDemo'
import {
  CircleCheckGlassIcon,
  InfoGlassIcon,
  OctagonAlertGlassIcon,
  TriangleAlertGlassIcon,
  XGlassIcon,
} from '@thesvg/ui-react'
import { isRecentDemoRefusal } from '@/lib/demoToast'
import { getDemoInfo } from '@/lib/demoStore'
import { noteErrorToast } from '@/lib/errorToastSignal'
import { LevelrailLoader } from '@/components/ui/levelrail-loader'
const toast = ToastPrimitive.createToastManager()

// Per-mutation onError toasts would stack a failure on the demo's read-only notice.
const addToast = toast.add.bind(toast)
toast.add = (options) => {
  if (
    options.type === 'error' &&
    getDemoInfo().enabled &&
    isRecentDemoRefusal()
  ) {
    return ''
  }
  if (options.type === 'error') noteErrorToast()
  return addToast(options)
}

function ToastProvider({ ...props }: ToastPrimitive.Provider.Props) {
  return <ToastPrimitive.Provider {...props} />
}

function ToastPortal({ ...props }: ToastPrimitive.Portal.Props) {
  return <ToastPrimitive.Portal data-slot="toast-portal" {...props} />
}

function ToastViewport({ className, ...props }: ToastPrimitive.Viewport.Props) {
  return (
    <ToastPrimitive.Viewport
      data-slot="toast-viewport"
      className={cn(
        'pointer-events-none fixed inset-x-4 bottom-4 z-50 mx-auto w-auto max-w-sm outline-none sm:right-4 sm:left-auto sm:mx-0 sm:w-full',
        className,
      )}
      {...props}
    />
  )
}

function Toast({ className, ...props }: ToastPrimitive.Root.Props) {
  return (
    <ToastPrimitive.Root
      data-slot="toast"
      className={cn(
        'group/toast pointer-events-auto absolute right-0 bottom-0 z-[calc(1000-var(--toast-index))] w-full origin-bottom glass glass-regular rounded-2xl text-popover-foreground will-change-transform outline-none select-none focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/50',
        '[--gap:0.75rem] [--height:var(--toast-frontmost-height,var(--toast-height))] [--offset-y:calc(var(--toast-offset-y)*-1+calc(var(--toast-index)*var(--gap)*-1)+var(--toast-swipe-movement-y))] [--peek:0.75rem] [--scale:calc(max(0,1-(var(--toast-index)*0.1)))] [--shrink:calc(1-var(--scale))]',
        'h-(--height) [transform:translateX(var(--toast-swipe-movement-x))_translateY(calc(var(--toast-swipe-movement-y)-(var(--toast-index)*var(--peek))-(var(--shrink)*var(--height))))_scale(var(--scale))] [transition:transform_500ms_cubic-bezier(0.22,1,0.36,1),opacity_500ms,height_150ms]',
        "after:absolute after:top-full after:left-0 after:h-[calc(var(--gap)+1px)] after:w-full after:content-['']",
        'data-expanded:h-(--toast-height) data-expanded:[transform:translateX(var(--toast-swipe-movement-x))_translateY(var(--offset-y))]',
        'data-limited:opacity-0 data-starting-style:[transform:translateY(150%)]',
        '[&[data-ending-style]:not([data-limited]):not([data-swipe-direction])]:[transform:translateY(150%)]',
        'data-ending-style:data-[swipe-direction=down]:[transform:translateY(calc(var(--toast-swipe-movement-y)+150%))]',
        'data-ending-style:data-[swipe-direction=left]:[transform:translateX(calc(var(--toast-swipe-movement-x)-150%))_translateY(var(--offset-y))]',
        'data-ending-style:data-[swipe-direction=right]:[transform:translateX(calc(var(--toast-swipe-movement-x)+150%))_translateY(var(--offset-y))]',
        'data-ending-style:data-[swipe-direction=up]:[transform:translateY(calc(var(--toast-swipe-movement-y)-150%))]',
        'data-expanded:data-ending-style:data-[swipe-direction=down]:[transform:translateY(calc(var(--toast-swipe-movement-y)+150%))]',
        'data-expanded:data-ending-style:data-[swipe-direction=left]:[transform:translateX(calc(var(--toast-swipe-movement-x)-150%))_translateY(var(--offset-y))]',
        'data-expanded:data-ending-style:data-[swipe-direction=right]:[transform:translateX(calc(var(--toast-swipe-movement-x)+150%))_translateY(var(--offset-y))]',
        'data-expanded:data-ending-style:data-[swipe-direction=up]:[transform:translateY(calc(var(--toast-swipe-movement-y)-150%))]',
        className,
      )}
      {...props}
    />
  )
}

function ToastContent({ className, ...props }: ToastPrimitive.Content.Props) {
  return (
    <ToastPrimitive.Content
      data-slot="toast-content"
      className={cn(
        'flex h-full items-center gap-3 overflow-hidden p-4 transition-opacity duration-250 ease-[cubic-bezier(0.22,1,0.36,1)] data-behind:opacity-0 data-expanded:opacity-100',
        className,
      )}
      {...props}
    />
  )
}

function ToastTitle({ className, ...props }: ToastPrimitive.Title.Props) {
  return (
    <ToastPrimitive.Title
      data-slot="toast-title"
      className={cn('text-sm font-medium', className)}
      {...props}
    />
  )
}

function ToastDescription({
  className,
  ...props
}: ToastPrimitive.Description.Props) {
  return (
    <ToastPrimitive.Description
      data-slot="toast-description"
      className={cn('text-sm text-muted-foreground', className)}
      {...props}
    />
  )
}

function ToastAction({
  className,
  render = <Button variant="outline" size="sm" />,
  ...props
}: ToastPrimitive.Action.Props) {
  return (
    <ToastPrimitive.Action
      data-slot="toast-action"
      render={render}
      className={cn('shrink-0', className)}
      {...props}
    />
  )
}

function ToastClose({
  className,
  children,
  render = <Button variant="ghost" size="icon-sm" />,
  ...props
}: ToastPrimitive.Close.Props) {
  const { t } = useTranslation()
  return (
    <ToastPrimitive.Close
      data-slot="toast-close"
      aria-label={t('actions.closeToast')}
      render={render}
      className={cn(
        "relative shrink-0 text-muted-foreground after:absolute after:-inset-2 after:content-[''] hover:text-foreground",
        className,
      )}
      {...props}
    >
      {children ?? <XGlassIcon size="1.4em" aria-hidden="true" />}
    </ToastPrimitive.Close>
  )
}

function ToastIcon({ type }: { type: string | undefined }) {
  let icon: React.ReactNode = null

  if (type === 'success') {
    icon = (
      <CircleCheckGlassIcon
        className="text-tone-success"
        size="1.4em"
        aria-hidden="true"
      />
    )
  }

  if (type === 'info') {
    icon = (
      <InfoGlassIcon
        className="text-tone-info"
        size="1.4em"
        aria-hidden="true"
      />
    )
  }

  if (type === 'warning') {
    icon = (
      <TriangleAlertGlassIcon
        className="text-tone-warning"
        size="1.7em"
        aria-hidden="true"
      />
    )
  }

  if (type === 'error') {
    icon = (
      <OctagonAlertGlassIcon
        size="1.4em"
        className="text-destructive"
        aria-hidden="true"
      />
    )
  }

  if (type === 'loading') {
    icon = <LevelrailLoader size="row" decorative />
  }

  if (!icon) {
    return null
  }

  return (
    <span
      data-slot="toast-icon"
      className="shrink-0 [&_svg]:pointer-events-none [&_svg:not([class*='size-'])]:size-5"
    >
      {icon}
    </span>
  )
}

function ToastList() {
  const { toasts } = ToastPrimitive.useToastManager()

  return toasts.map((toastItem) => (
    <Toast key={toastItem.id} toast={toastItem}>
      <ToastContent>
        <ToastIcon type={toastItem.type} />
        <div className="flex min-w-0 flex-1 flex-col gap-1">
          <ToastTitle />
          <ToastDescription />
        </div>
        <ToastAction />
        <ToastClose />
      </ToastContent>
    </Toast>
  ))
}

function Toaster({
  children,
  toastManager = toast,
  ...props
}: ToastPrimitive.Provider.Props) {
  // The demo centers toasts so they clear the bottom-right tour chip and the sidebar footer.
  const isDemo = useIsDemo()
  return (
    <ToastProvider toastManager={toastManager} {...props}>
      {children}
      <ToastPortal>
        <ToastViewport
          className={
            isDemo
              ? 'sm:right-auto sm:left-1/2 sm:mx-0 sm:-translate-x-1/2'
              : undefined
          }
        >
          <ToastList />
        </ToastViewport>
      </ToastPortal>
    </ToastProvider>
  )
}

const createToastManager = ToastPrimitive.createToastManager
const useToastManager = ToastPrimitive.useToastManager

/** Shorthand for a toast's actionProps: a labeled button that runs onClick. */
function toastAction(
  label: React.ReactNode,
  onClick: () => void,
): React.ComponentPropsWithoutRef<'button'> {
  return { children: label, onClick }
}

/** How long the Undo toast stays and how long a soft delete is held back. */
export const UNDO_TOAST_MS = 8000

export interface UndoableOptions {
  title: string
  undoLabel: string
  /** Runs once when the window expires, the page unloads or the owner unmounts. */
  onCommit: () => void
  /** Optional revert for actions that already happened (for example a local pin). */
  onUndo?: () => void
  durationMs?: number
}

export interface UndoableHandle {
  undo: () => void
  /** Commit now, as when the owning component unmounts. */
  flush: () => void
}

const pendingUndoables = new Set<UndoableHandle>()

if (typeof window !== 'undefined') {
  // A reload or tab close must not drop a delete the user already confirmed by not undoing.
  window.addEventListener('pagehide', () => {
    for (const h of [...pendingUndoables]) h.flush()
  })
}

/** Shows an Undo toast and commits the action after the window unless undone. */
function toastUndo(opts: UndoableOptions): UndoableHandle {
  const durationMs = opts.durationMs ?? UNDO_TOAST_MS
  let settled = false
  let toastId = ''
  const finish = (): boolean => {
    if (settled) return false
    settled = true
    clearTimeout(timer)
    pendingUndoables.delete(handle)
    if (toastId) toast.close(toastId)
    return true
  }
  const handle: UndoableHandle = {
    undo: () => {
      if (finish()) opts.onUndo?.()
    },
    flush: () => {
      if (finish()) opts.onCommit()
    },
  }
  pendingUndoables.add(handle)
  const timer = setTimeout(handle.flush, durationMs)
  toastId = toast.add({
    title: opts.title,
    type: 'info',
    timeout: durationMs,
    actionProps: toastAction(opts.undoLabel, handle.undo),
  })
  return handle
}

/** Same as toastUndo, but pending actions commit when the calling component unmounts. */
function useUndoable() {
  const handles = React.useRef(new Set<UndoableHandle>())
  React.useEffect(() => {
    const current = handles.current
    return () => {
      for (const h of [...current]) h.flush()
    }
  }, [])
  return React.useCallback((opts: UndoableOptions): UndoableHandle => {
    const handle = toastUndo({
      ...opts,
      onCommit: () => {
        handles.current.delete(handle)
        opts.onCommit()
      },
      onUndo: () => {
        handles.current.delete(handle)
        opts.onUndo?.()
      },
    })
    handles.current.add(handle)
    return handle
  }, [])
}

export {
  toastUndo,
  useUndoable,
  Toaster,
  Toast,
  ToastAction,
  ToastClose,
  ToastContent,
  ToastDescription,
  ToastPortal,
  ToastProvider,
  ToastTitle,
  ToastViewport,
  createToastManager,
  toast,
  toastAction,
  useToastManager,
}

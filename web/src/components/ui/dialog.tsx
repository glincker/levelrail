'use client'

import '@/styles/material.css'
import * as React from 'react'
import { Dialog as DialogPrimitive } from '@base-ui/react/dialog'
import { useTranslation } from 'react-i18next'
import { cva, type VariantProps } from 'class-variance-authority'

import { cn } from '@/lib/utils'
import { nativeButtonFromRender } from '@/lib/nativeButton'
import { Button } from '@/components/ui/button'
import { CornerButton, CornerTab } from '@/components/ui/corner-tab'
import { XGlassIcon } from '@thesvg/ui-react'
function Dialog({ ...props }: DialogPrimitive.Root.Props) {
  return <DialogPrimitive.Root data-slot="dialog" {...props} />
}

function DialogTrigger({ ...props }: DialogPrimitive.Trigger.Props) {
  return (
    <DialogPrimitive.Trigger
      data-slot="dialog-trigger"
      {...props}
      nativeButton={nativeButtonFromRender(props.render, props.nativeButton)}
    />
  )
}

function DialogPortal({ ...props }: DialogPrimitive.Portal.Props) {
  return <DialogPrimitive.Portal data-slot="dialog-portal" {...props} />
}

function DialogClose({ ...props }: DialogPrimitive.Close.Props) {
  return (
    <DialogPrimitive.Close
      data-slot="dialog-close"
      {...props}
      nativeButton={nativeButtonFromRender(props.render, props.nativeButton)}
    />
  )
}

function DialogOverlay({
  className,
  ...props
}: DialogPrimitive.Backdrop.Props) {
  return (
    <DialogPrimitive.Backdrop
      data-slot="dialog-overlay"
      className={cn(
        'motion-scrim fixed inset-0 isolate z-50 bg-black/60 data-starting-style:opacity-0 data-ending-style:opacity-0',
        className,
      )}
      {...props}
    />
  )
}

// One `minmax(0,1fr)` column so a long unbreakable child cannot widen the popup.
const dialogContentVariants = cva(
  'fixed z-50 grid grid-cols-[minmax(0,1fr)] gap-4 menu-surface motion-overlay rounded-container p-(--glinr-dialog-pad) text-sm text-foreground outline-none',
  {
    variants: {
      size: {
        // The height cap makes the body scroll instead of the popup leaving the screen.
        default:
          'inset-x-0 bottom-0 max-h-[90dvh] w-full rounded-b-none pb-[max(var(--glinr-dialog-pad),env(safe-area-inset-bottom))] sm:inset-x-auto sm:bottom-auto sm:top-1/2 sm:left-1/2 sm:max-h-[85vh] sm:max-w-(--glinr-dialog-w-form) sm:-translate-x-1/2 sm:-translate-y-1/2 sm:rounded-b-container sm:pb-(--glinr-dialog-pad)',
        // Confirm and rich reuse the centered default and only change the width token.
        confirm:
          // wrap-anywhere: image digests have no break points and would clip.
          'wrap-anywhere inset-x-0 bottom-0 max-h-[90dvh] w-full rounded-b-none pb-[max(var(--glinr-dialog-pad),env(safe-area-inset-bottom))] sm:inset-x-auto sm:bottom-auto sm:top-1/2 sm:left-1/2 sm:max-h-[85vh] sm:max-w-(--glinr-dialog-w-confirm) sm:-translate-x-1/2 sm:-translate-y-1/2 sm:rounded-b-container sm:pb-(--glinr-dialog-pad)',
        rich: 'inset-x-0 bottom-0 max-h-[90dvh] w-full rounded-b-none pb-[max(var(--glinr-dialog-pad),env(safe-area-inset-bottom))] sm:inset-x-auto sm:bottom-auto sm:top-1/2 sm:left-1/2 sm:max-h-[85vh] sm:max-w-(--glinr-dialog-w-rich) sm:-translate-x-1/2 sm:-translate-y-1/2 sm:rounded-b-container sm:pb-(--glinr-dialog-pad)',
        // Inset, not edge to edge, so the footer radius still matches the popup corners.
        fullscreen:
          'inset-0 w-auto max-w-none rounded-none pb-[max(var(--glinr-dialog-pad),env(safe-area-inset-bottom))] sm:inset-6 sm:rounded-container sm:pb-(--glinr-dialog-pad)',
      },
    },
    defaultVariants: {
      size: 'default',
    },
  },
)

// Bleeds to the popup edges so the thin bar sits at the right; padding keeps content in place.
const BODY = cn(
  'flex min-h-0 flex-auto flex-col [gap:inherit] overflow-x-hidden overflow-y-auto',
  '-ms-(--glinr-dialog-pad) -me-[calc(var(--glinr-dialog-pad)-0.125rem)] ps-(--glinr-dialog-pad) pe-[calc(var(--glinr-dialog-pad)-0.125rem)]',
  '[&::-webkit-scrollbar-track]:my-3',
  'first:[&::-webkit-scrollbar-track]:mt-12',
  '[&>*:not(.flex-1):not(.min-h-0)]:shrink-0',
)

function DialogContent({
  className,
  children,
  showCloseButton = true,
  size,
  glass = true,
  ...props
}: DialogPrimitive.Popup.Props &
  VariantProps<typeof dialogContentVariants> & {
    showCloseButton?: boolean
    /** Glass is the default; pass false for a solid surface. */
    glass?: boolean
  }) {
  const { t } = useTranslation('common')
  // Direct header and footer stay outside the scroller; nested ones (in a form) stick within it.
  const items = React.Children.toArray(children)
  const isA = (node: React.ReactNode, type: React.ElementType) =>
    React.isValidElement(node) && node.type === type
  const header = items.find((c) => isA(c, DialogHeader))
  const footer = items.find((c) => isA(c, DialogFooter))
  const body = items.filter((c) => c !== header && c !== footer)
  return (
    <DialogPortal>
      <DialogOverlay />
      <DialogPrimitive.Popup
        data-slot="dialog-content"
        className={cn(
          dialogContentVariants({ size, className }),
          // The popup never scrolls, so the bar stays off the rounded corners and the close tab.
          'flex! flex-col! overflow-hidden! [&>[data-slot=dialog-footer]]:-mb-(--glinr-dialog-pad)',
          !glass && 'menu-surface-solid',
        )}
        {...props}
      >
        {header}
        <div
          data-slot="dialog-body"
          // Without a direct footer the scroller runs to the popup edge, so a nested footer sits flush.
          className={cn(
            BODY,
            !footer && '-mb-(--glinr-dialog-pad) pb-(--glinr-dialog-pad)',
          )}
        >
          {body}
        </div>
        {footer}
        {showCloseButton && (
          // Last in tab order so initial focus skips Close; absolute so layout classes cannot move it.
          <CornerTab data-slot="dialog-controls" fade={!header}>
            <DialogPrimitive.Close
              data-slot="dialog-close"
              render={<CornerButton data-tab="close" />}
            >
              <XGlassIcon size="1.2em" />
              <span className="sr-only">
                {t('sheet.close', { defaultValue: 'Close' })}
              </span>
            </DialogPrimitive.Close>
          </CornerTab>
        )}
      </DialogPrimitive.Popup>
    </DialogPortal>
  )
}

function DialogHeader({ className, ...props }: React.ComponentProps<'div'>) {
  return (
    <div
      data-slot="dialog-header"
      className={cn(
        'relative flex shrink-0 flex-col gap-1.5 pe-14 pb-3 after:pointer-events-none after:absolute after:inset-y-0 after:inset-x-[calc(-1*var(--glinr-dialog-pad))] after:border-b after:border-foreground/8',
        className,
      )}
      {...props}
    />
  )
}

function DialogFooter({
  className,
  showCloseButton = false,
  children,
  ...props
}: React.ComponentProps<'div'> & {
  showCloseButton?: boolean
}) {
  const { t } = useTranslation('common')
  return (
    <div
      data-slot="dialog-footer"
      className={cn(
        'sticky bottom-[calc(-1*var(--glinr-dialog-pad))] z-10 -mx-(--glinr-dialog-pad) flex shrink-0 flex-col-reverse gap-2 border-t border-foreground/10 bg-(--menu-solid,var(--color-popover)) px-(--glinr-dialog-pad) py-3 last:-mb-(--glinr-dialog-pad) max-sm:*:data-[slot=button]:w-full sm:flex-row sm:justify-end',
        className,
      )}
      {...props}
    >
      {children}
      {showCloseButton && (
        <DialogPrimitive.Close render={<Button variant="outline" />}>
          {t('sheet.close', { defaultValue: 'Close' })}
        </DialogPrimitive.Close>
      )}
    </div>
  )
}

function DialogTitle({ className, ...props }: DialogPrimitive.Title.Props) {
  return (
    <DialogPrimitive.Title
      data-slot="dialog-title"
      tabIndex={-1}
      className={cn(
        'text-base leading-snug font-semibold outline-none',
        className,
      )}
      {...props}
    />
  )
}

function DialogDescription({
  className,
  ...props
}: DialogPrimitive.Description.Props) {
  return (
    <DialogPrimitive.Description
      data-slot="dialog-description"
      className={cn(
        'text-sm text-muted-foreground *:[a]:underline *:[a]:underline-offset-3 *:[a]:hover:text-foreground',
        className,
      )}
      {...props}
    />
  )
}

export {
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogOverlay,
  DialogPortal,
  DialogTitle,
  DialogTrigger,
}

import type * as React from 'react'

import { cn } from '@/lib/utils'

/** The window controls in the corner of modals and sheets, on the surface itself with no plate of their own. */
export function CornerTab({
  className,
  fade = false,
  ...props
}: React.ComponentProps<'div'> & {
  /** Softens content that scrolls under the controls; for surfaces without a header. */
  fade?: boolean
}) {
  return (
    <div
      className={cn(
        'absolute end-0 top-0 z-30 flex items-start overflow-hidden rounded-es-2xl rounded-se-container',
        fade && 'bg-linear-to-bl from-(--menu-solid) from-60% to-transparent',
        className,
      )}
      {...props}
    />
  )
}

/** One window control: 44px hit area that fills and grows on hover and focus; close turns red. */
export function CornerButton({
  className,
  type = 'button',
  ...props
}: React.ComponentProps<'button'>) {
  return (
    <button
      type={type}
      className={cn(
        'inline-flex h-11 min-w-11 shrink-0 cursor-pointer items-center justify-center gap-1.5 bg-transparent px-2 text-muted-foreground outline-none first:rounded-es-2xl',
        'hover:h-13 hover:min-w-13 hover:bg-primary hover:text-primary-foreground first:hover:rounded-es-3xl',
        'focus-visible:h-13 focus-visible:min-w-13 focus-visible:bg-primary focus-visible:text-primary-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-inset first:focus-visible:rounded-es-3xl',
        'active:h-11 active:bg-primary/80 motion-safe:transition-[height,min-width,border-radius,background-color,color] motion-safe:duration-150',
        '[&>svg]:motion-safe:transition-transform [&>svg]:motion-safe:duration-200 data-[tab=close]:hover:[&>svg]:rotate-90 data-[tab=close]:focus-visible:[&>svg]:rotate-90',
        'data-[tab=close]:hover:bg-destructive data-[tab=close]:hover:text-white data-[tab=close]:focus-visible:bg-destructive data-[tab=close]:focus-visible:text-white data-[tab=close]:active:bg-destructive/80',
        className,
      )}
      {...props}
    />
  )
}

// ref: 96dce509272e

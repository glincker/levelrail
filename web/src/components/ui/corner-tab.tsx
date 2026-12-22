import type * as React from 'react'

import { cn } from '@/lib/utils'

/** The corner plate shared by modals and sheets; its segments are the tab, so hover reshapes the tab itself. */
export function CornerTab({
  className,
  ...props
}: React.ComponentProps<'div'>) {
  return (
    <div
      className={cn(
        'absolute end-0 top-0 z-30 flex items-start overflow-hidden rounded-es-2xl rounded-se-container',
        className,
      )}
      {...props}
    />
  )
}

// Black in every theme so it never fades into the modal; close turns red.
/** One segment of the tab: 44px hit area, deeper curve and a little growth on hover and focus. */
export function CornerButton({
  className,
  type = 'button',
  ...props
}: React.ComponentProps<'button'>) {
  return (
    <button
      type={type}
      className={cn(
        'inline-flex h-11 min-w-11 shrink-0 cursor-pointer items-center justify-center gap-1.5 bg-black px-2 text-white outline-none ring-1 ring-inset ring-white/10 first:rounded-es-2xl',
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

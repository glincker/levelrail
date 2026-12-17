import type { ComponentProps } from 'react'
import { ChevronDownGlassIcon } from '@thesvg/ui-react'
import { cn } from '@/lib/utils'

/** Summary is the <summary> of a <details>, with our chevron in place of the browser triangle. */
export function Summary({
  className,
  children,
  ...props
}: ComponentProps<'summary'>) {
  return (
    <summary
      data-slot="summary"
      className={cn(
        'flex cursor-pointer list-none items-center gap-1.5 rounded-md outline-none select-none focus-visible:ring-2 focus-visible:ring-ring [&::-webkit-details-marker]:hidden',
        className,
      )}
      {...props}
    >
      <ChevronDownGlassIcon
        aria-hidden="true"
        className="size-4 shrink-0 -rotate-90 text-muted-foreground transition-transform motion-reduce:transition-none [details[open]>summary>&]:rotate-0"
      />
      {children}
    </summary>
  )
}

// ref: 465d9a98278d

import * as React from 'react'

import { cn } from '@/lib/utils'
import { useFieldControl } from '@/components/ui/field-context'

function Textarea({ className, ...props }: React.ComponentProps<'textarea'>) {
  const wired = useFieldControl(props)
  return (
    <textarea
      data-slot="textarea"
      className={cn(
        'flex field-sizing-content min-h-16 w-full rounded-(--glinr-radius-control) border border-input bg-transparent look-glass:border-(--glinr-border-control) look-glass:bg-(--glinr-surface-raised) look-glass:dark:border-white/8 look-glass:dark:bg-white/8 px-2.5 py-2 text-base transition-colors outline-none placeholder:text-muted-foreground focus-visible:ring-2 focus-visible:ring-(--glinr-accent-solid) focus-visible:ring-offset-2 focus-visible:ring-offset-background disabled:cursor-not-allowed disabled:bg-input/50 disabled:opacity-50 aria-invalid:border-destructive aria-invalid:inset-ring-1 aria-invalid:inset-ring-destructive/50 md:text-sm dark:bg-input/30 dark:disabled:bg-input/80',
        className,
      )}
      {...props}
      {...wired}
    />
  )
}

export { Textarea }

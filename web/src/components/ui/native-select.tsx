import { cn } from '@/lib/utils'
import '@/styles/select.css'

// Opaque tokens and an explicit color-scheme keep the native option list
// readable in dark mode, where a transparent select shows a white list.
function NativeSelect({ className, ...props }: React.ComponentProps<'select'>) {
  return (
    <select
      data-slot="native-select"
      className={cn(
        'h-(--glinr-control-h) rounded-(--glinr-radius-control) border border-input bg-(--glinr-surface-raised) pr-2.5 pl-3 text-sm text-foreground shadow-[var(--glinr-elev-1)] transition-colors hover:bg-accent dark:border-transparent dark:bg-foreground/8 dark:hover:bg-foreground/12 [color-scheme:light] focus-visible:border-ring focus-visible:ring-2 focus-visible:ring-ring disabled:cursor-not-allowed disabled:opacity-50 pointer-coarse:h-11 dark:[color-scheme:dark] [&_option]:bg-popover [&_option]:text-popover-foreground',
        className,
      )}
      {...props}
    />
  )
}

export { NativeSelect }

import { useRef, useState } from 'react'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'
import { CopyButton } from '@/components/ui/copy-button'
import { cn } from '@/lib/utils'
import { shortVersion } from './versionHistory'

/** RevealText shows a short form and the full value, with copy, on hover, focus or tap. */
export function RevealText({
  short,
  full,
  className,
}: {
  short: string
  full: string
  className?: string
}) {
  const [open, setOpen] = useState(false)
  // Pointer focus is left to the click, and closing must not reopen on the returned focus.
  const skipFocus = useRef(false)
  if (short === full) return <span className={className}>{full}</span>
  return (
    <Popover
      open={open}
      onOpenChange={(next) => {
        if (!next) skipFocus.current = true
        setOpen(next)
      }}
    >
      <PopoverTrigger
        openOnHover
        delay={150}
        onPointerDown={() => {
          skipFocus.current = true
        }}
        onFocus={() => {
          if (!skipFocus.current) setOpen(true)
        }}
        onBlur={() => {
          skipFocus.current = false
        }}
        className={cn(
          'rounded-sm text-left underline decoration-dotted decoration-1 underline-offset-4 outline-none focus-visible:ring-2 focus-visible:ring-ring',
          className,
        )}
      >
        {short}
      </PopoverTrigger>
      <PopoverContent scrim={false} className="w-auto max-w-xs">
        <div className="flex items-center gap-2">
          <code className="min-w-0 font-mono text-xs break-all">{full}</code>
          <CopyButton value={full} />
        </div>
      </PopoverContent>
    </Popover>
  )
}

/** VersionText keeps long development build names readable. */
export function VersionText({
  value,
  className,
}: {
  value: string
  className?: string
}) {
  return (
    <RevealText
      short={shortVersion(value)}
      full={value}
      className={className}
    />
  )
}

// ref: 81db02d460b7

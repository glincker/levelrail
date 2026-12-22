import type { ReactNode } from 'react'
import {
  Popover,
  PopoverContent,
  PopoverTitle,
  PopoverTrigger,
} from '@/components/ui/popover'
import { cn } from '@/lib/utils'
import { DockTip } from './DockTip'

export const DOCK_ROUND =
  'relative flex size-10 shrink-0 items-center justify-center rounded-full text-muted-foreground outline-none transition-colors hover:bg-foreground/8 hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring active:shadow-inner aria-expanded:bg-foreground/8 aria-expanded:text-foreground aria-expanded:shadow-inner pointer-coarse:size-11 [&_svg]:size-5'

/** A round dock button that opens its content; closing it only folds it away. */
export function DockBubble({
  label,
  icon,
  badge,
  tone = 'accent',
  title = true,
  tip = label,
  motion,
  children,
}: {
  label: string
  icon: ReactNode
  badge?: number
  tone?: 'accent' | 'warning' | 'danger'
  /** Turn off when the content brings its own heading. */
  title?: boolean
  /** Tooltip text when it says more than the label. */
  tip?: string
  /** Names the icon motion in dockMotion.css. */
  motion?: 'bell' | 'arc'
  children: ReactNode
}) {
  return (
    <Popover>
      <DockTip label={tip}>
        <PopoverTrigger
          aria-label={label}
          data-motion={motion}
          className={DOCK_ROUND}
        >
          {icon}
          {badge ? (
            <span
              aria-hidden="true"
              className={cn(
                'absolute top-1.5 right-1.5 flex h-4 min-w-4 items-center justify-center rounded-full bg-card px-1 text-[0.625rem] leading-none font-semibold tabular-nums ring-1 ring-current',
                tone === 'danger'
                  ? 'text-tone-danger'
                  : tone === 'warning'
                    ? 'text-tone-warning'
                    : 'text-foreground',
              )}
            >
              {badge}
            </span>
          ) : null}
        </PopoverTrigger>
      </DockTip>
      <PopoverContent
        align="end"
        sideOffset={8}
        className="max-h-(--available-height) w-[min(26rem,92vw)] overflow-y-auto"
      >
        {title ? <PopoverTitle className="px-1">{label}</PopoverTitle> : null}
        {children}
      </PopoverContent>
    </Popover>
  )
}

// ref: 7fed4580fc70

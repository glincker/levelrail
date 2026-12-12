import { Progress as ProgressPrimitive } from '@base-ui/react/progress'
import { ProgressIndicator, ProgressTrack } from '@/components/ui/progress'
import { cn } from '@/lib/utils'
import { TONE, type Tone } from './tone'

export interface FillBarProps {
  /** Percentage filled; values outside 0 to 100 are clamped. */
  value: number
  /** Accessible name. The caller shows the percentage and state as text. */
  label: string
  tone?: Tone
  className?: string
}

/** FillBar is a thin determinate bar for how full something is. */
export function FillBar({
  value,
  label,
  tone = 'neutral',
  className,
}: FillBarProps) {
  return (
    <ProgressPrimitive.Root
      value={Math.min(100, Math.max(0, value))}
      aria-label={label}
      data-tone={tone}
      className={cn('w-full', className)}
    >
      <ProgressTrack className="h-1.5">
        <ProgressIndicator
          className={cn(TONE[tone].solid, 'motion-reduce:transition-none')}
        />
      </ProgressTrack>
    </ProgressPrimitive.Root>
  )
}

// ref: 78d89b62d440

import type { ReactNode } from 'react'
import { cn } from '@/lib/utils'

export type GlassTileTone =
  'accent' | 'success' | 'warning' | 'danger' | 'muted'

// The box only reserves room, so icons of different shapes line up in a list.
const SIZES = {
  sm: 'size-6 [&_svg]:size-5.5',
  md: 'size-8 [&_svg]:size-7',
  lg: 'size-10 [&_svg]:size-9',
}

// Neutral unless the colour says something about state.
const TONES: Record<GlassTileTone, string> = {
  accent: 'text-foreground/80',
  muted: 'text-muted-foreground',
  success: 'text-tone-success',
  warning: 'text-tone-warning',
  danger: 'text-tone-danger',
}

/** GlassTile sizes and aligns one Glass icon, with no plate behind it. It is decoration: the text beside it names the thing. */
export function GlassTile({
  tone = 'accent',
  size = 'md',
  className,
  children,
}: {
  tone?: GlassTileTone
  size?: keyof typeof SIZES
  className?: string
  children: ReactNode
}) {
  return (
    <span
      aria-hidden="true"
      data-slot="glass-tile"
      data-tone={tone}
      className={cn(
        'flex shrink-0 items-center justify-center',
        SIZES[size],
        TONES[tone],
        className,
      )}
    >
      {children}
    </span>
  )
}

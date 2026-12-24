import '@/styles/material.css'
import type { ReactNode } from 'react'
import { cn } from '@/lib/utils'

export type GlassTileTone =
  'accent' | 'success' | 'warning' | 'danger' | 'muted'

const SIZES = {
  sm: 'size-8 rounded-inner [&_svg]:size-5.5',
  md: 'size-10 rounded-element [&_svg]:size-7',
  lg: 'size-12 rounded-element [&_svg]:size-8.5',
}

/** GlassTile is a raised, tinted glass block for one Glass icon. It is decoration: the text beside it names the thing. */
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
        'glass-tile flex shrink-0 items-center justify-center',
        SIZES[size],
        className,
      )}
    >
      {children}
    </span>
  )
}

import type { ReactNode } from 'react'
import { cn } from '@/lib/utils'
import { TONE, type Tone } from '../kit/tone'

export function Card({
  label,
  className,
  children,
}: Readonly<{ label: string; className?: string; children: ReactNode }>) {
  return (
    <section
      aria-label={label}
      className={cn(
        'flex min-w-0 flex-col gap-3 rounded-xl bg-card p-4 text-sm text-card-foreground shadow-card ring-1 ring-foreground/10',
        className,
      )}
    >
      {children}
    </section>
  )
}

export function Dot({ tone }: Readonly<{ tone: Tone }>) {
  return (
    <span
      aria-hidden="true"
      className={cn('size-2.5 shrink-0 rounded-full', TONE[tone].solid)}
    />
  )
}

// ref: 77de3907ba3c

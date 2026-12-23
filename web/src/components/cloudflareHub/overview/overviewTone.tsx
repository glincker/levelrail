import type { ComponentType, ReactNode, SVGProps } from 'react'
import { ArrowRightGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { CARD_SURFACE as SHARED_CARD_SURFACE } from '@/components/ui/card'

export type Tone = 'success' | 'warning' | 'danger' | 'neutral'
export type Glyph = ComponentType<SVGProps<SVGSVGElement>>

// Full class strings so Tailwind can see them; one table per surface keeps tones consistent.
const TONE_PILL: Record<Tone, string> = {
  success: 'border-tone-success-border bg-tone-success-soft text-tone-success',
  warning: 'border-tone-warning-border bg-tone-warning-soft text-tone-warning',
  danger: 'border-tone-danger-border bg-tone-danger-soft text-tone-danger',
  neutral: 'border-tone-neutral-border bg-tone-neutral-soft text-tone-neutral',
}
const TONE_DOT: Record<Tone, string> = {
  success: 'bg-tone-success-solid',
  warning: 'bg-tone-warning-solid',
  danger: 'bg-tone-danger-solid',
  neutral: 'bg-tone-neutral-solid',
}

// Shared card surface plus the overview layout.
export const CARD_SURFACE = `${SHARED_CARD_SURFACE} flex h-full flex-col gap-3 p-4 text-card-foreground`

export function StatusPill({
  tone,
  children,
  className = '',
}: Readonly<{ tone: Tone; children: ReactNode; className?: string }>) {
  return (
    <span
      className={`inline-flex w-fit items-center gap-1.5 rounded-full border px-2.5 py-0.5 text-xs font-medium ${TONE_PILL[tone]} ${className}`}
    >
      <span
        aria-hidden="true"
        className={`size-1.5 rounded-full ${TONE_DOT[tone]}`}
      />
      {children}
    </span>
  )
}

export function ToneTile({
  tone,
  icon: Icon,
}: Readonly<{ tone: Tone; icon: Glyph }>) {
  return (
    <span
      aria-hidden="true"
      className={`inline-flex size-8 shrink-0 items-center justify-center rounded-lg border ${TONE_PILL[tone]}`}
    >
      <Icon className="size-4" />
    </span>
  )
}

export function CardHead({
  tone,
  icon,
  title,
  tile,
}: Readonly<{ tone: Tone; icon?: Glyph; title: string; tile?: ReactNode }>) {
  return (
    <div className="flex items-center gap-2.5">
      {tile ?? (icon ? <ToneTile tone={tone} icon={icon} /> : null)}
      <h2 className="text-sm font-semibold text-foreground">{title}</h2>
    </div>
  )
}

// Footer action pinned to the bottom edge of an equal-height card.
export function CardAction({
  children,
  onClick,
}: Readonly<{ children: ReactNode; onClick: () => void }>) {
  return (
    <div className="mt-auto flex border-t border-border pt-2">
      <Button
        type="button"
        size="sm"
        variant="link"
        className="-ml-2 gap-1 px-2 font-medium"
        onClick={onClick}
      >
        {children}
        <ArrowRightGlassIcon aria-hidden="true" className="size-3.5" />
      </Button>
    </div>
  )
}

// ref: 96174d8c677b

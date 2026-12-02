import type { ReactNode } from 'react'
import { Card } from '@/components/ui/card'
import { cn } from '@/lib/utils'

// Static class names so Tailwind can see them; the seed hash picks a stable pair.
const TONES = [
  { banner: 'bg-tone-info-soft', logo: 'bg-tone-info-soft text-tone-info-fg' },
  {
    banner: 'bg-tone-success-soft',
    logo: 'bg-tone-success-soft text-tone-success-fg',
  },
  {
    banner: 'bg-tone-warning-soft',
    logo: 'bg-tone-warning-soft text-tone-warning-fg',
  },
  {
    banner: 'bg-tone-accent-soft',
    logo: 'bg-tone-accent-soft text-tone-accent-fg',
  },
  {
    banner: 'bg-tone-danger-soft',
    logo: 'bg-tone-danger-soft text-tone-danger-fg',
  },
  {
    banner: 'bg-tone-neutral-soft',
    logo: 'bg-tone-neutral-soft text-tone-neutral-fg',
  },
] as const

export function resourceTone(seed: string) {
  let h = 0
  for (const ch of seed) h = (h * 31 + ch.charCodeAt(0)) >>> 0
  return TONES[h % TONES.length] ?? TONES[0]
}

/** Flat pastel strip that gives a card an identity color without art. */
export function ResourceBanner({
  seed,
  className,
}: Readonly<{ seed: string; className?: string }>) {
  return (
    <div
      aria-hidden="true"
      data-slot="resource-banner"
      className={cn('h-12 w-full', resourceTone(seed).banner, className)}
    />
  )
}

/** Class for the title link so the whole card is one click target. */
export const RESOURCE_CARD_LINK =
  "truncate font-medium text-foreground outline-none after:absolute after:inset-0 after:content-['']"

export interface ResourceCardProps {
  /** Stable id or name that picks the banner and fallback logo color. */
  seed: string
  /** Brand logo or avatar; falls back to the first letter of fallbackName. */
  logo?: ReactNode
  fallbackName: string
  /** Usually a Link with RESOURCE_CARD_LINK. */
  title: ReactNode
  badges?: ReactNode
  description?: ReactNode
  meta?: ReactNode
  /** Overflow menu trigger; sits above the stretched title link. */
  menu?: ReactNode
  className?: string
}

/** One resource as a card: pastel banner, overlapping logo, title, quiet meta, overflow menu. */
export function ResourceCard({
  seed,
  logo,
  fallbackName,
  title,
  badges,
  description,
  meta,
  menu,
  className,
}: ResourceCardProps) {
  const tone = resourceTone(seed)
  return (
    <Card
      size="sm"
      data-slot="resource-card"
      className={cn(
        'relative h-full gap-3 transition-colors focus-within:ring-2 focus-within:ring-ring hover:bg-foreground/5 motion-reduce:transition-none',
        className,
      )}
    >
      <div className="-mt-(--card-spacing)">
        <ResourceBanner seed={seed} />
      </div>
      <div className="flex items-start gap-3 px-(--card-spacing)">
        <span
          aria-hidden="true"
          className={cn(
            '-mt-9 flex size-11 shrink-0 items-center justify-center overflow-hidden rounded-xl text-base font-semibold ring-2 ring-card [&_svg]:size-6',
            logo ? 'bg-card' : tone.logo,
          )}
        >
          {logo ?? fallbackName.slice(0, 1).toUpperCase()}
        </span>
        <div className="min-w-0 flex-1">
          <div className="flex min-w-0 items-center gap-2">
            {title}
            {badges}
          </div>
          {description ? (
            <p className="mt-0.5 line-clamp-1 text-sm text-muted-foreground">
              {description}
            </p>
          ) : null}
          {meta ? (
            <div className="mt-1 flex flex-wrap items-center gap-x-3 text-xs text-muted-foreground">
              {meta}
            </div>
          ) : null}
        </div>
        {menu ? <div className="relative z-10 shrink-0">{menu}</div> : null}
      </div>
    </Card>
  )
}

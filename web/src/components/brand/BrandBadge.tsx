import { ShieldCheckGlassIcon } from '@thesvg/ui-react'
import { cn } from '@/lib/utils'
import { BrandTile, type BrandTileSize } from '../BrandLogoBadge'
import { monogramTint } from '../cloudflareHub/zonePicker/zoneMonogram'
import { resolveBrand } from './brandRegistry'
import { TruncatedText } from '@/components/ui/TruncatedText'

type BadgeSize = Extract<BrandTileSize, 'xs' | 'sm' | 'md'>

const TEXT: Record<BadgeSize, string> = {
  xs: 'text-xs',
  sm: 'text-sm',
  md: 'text-base',
}

// Logo plus display name for a CA, DNS host or tunnel named by a raw slug.
// logoOnly keeps the name as tooltip and accessible label.
export function BrandBadge({
  slug,
  size = 'sm',
  logoOnly = false,
  className,
}: Readonly<{
  slug: string | undefined | null
  size?: BadgeSize
  logoOnly?: boolean
  className?: string
}>) {
  const { name, entry } = resolveBrand(slug)
  const tile = (
    <BrandTile
      name={entry?.icon ?? ''}
      label={name}
      size={size}
      labelled={logoOnly}
      className={cn(!entry?.icon && !entry?.shield && monogramTint(name))}
    >
      {entry?.shield ? (
        <ShieldCheckGlassIcon className="size-3.5 text-neutral-700" />
      ) : undefined}
    </BrandTile>
  )
  if (logoOnly) {
    return (
      <span title={name} className={cn('inline-flex', className)}>
        {tile}
      </span>
    )
  }
  return (
    <span
      className={cn(
        'inline-flex min-w-0 items-center gap-1.5',
        TEXT[size],
        className,
      )}
    >
      {tile}
      <TruncatedText as="span" text={name} className="truncate" />
    </span>
  )
}

// ref: ea559f438581

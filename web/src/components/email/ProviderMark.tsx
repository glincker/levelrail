import { MailGlassIcon } from '@thesvg/ui-react'
import { cn } from '@/lib/utils'
import { isBrandIconName } from '../BrandIcon'
import { BrandLogoBadge, BrandTile } from '../BrandLogoBadge'

/** ProviderMark shows a provider's thesvg mark, falling back to a monogram tile (never a blank one). */
export function ProviderMark({
  logoId,
  label,
  generic = false,
  large = false,
}: {
  logoId?: string
  label: string
  /** Protocol rather than a company (SMTP): a generic envelope fits better than a letter. */
  generic?: boolean
  /** The size of a picker tile's logo. */
  large?: boolean
}) {
  const fallback = generic ? (
    <MailGlassIcon
      className={cn('text-muted-foreground', large ? 'size-6' : 'size-5')}
      aria-hidden="true"
    />
  ) : (
    <BrandTile name={logoId ?? label} label={label} size="xs" />
  )
  if (!logoId) {
    return generic ? (
      <span
        className={cn(
          'inline-flex shrink-0 items-center justify-center rounded-md bg-muted ring-1 ring-border',
          large ? 'size-(--glinr-tile-size)' : 'size-6',
        )}
      >
        {fallback}
      </span>
    ) : (
      <BrandTile name={label} label={label} size={large ? 'md' : 'sm'} />
    )
  }
  if (large && isBrandIconName(logoId))
    return <BrandTile name={logoId} label={label} />
  return (
    <BrandLogoBadge
      logoId={logoId}
      className={large ? 'size-(--glinr-tile-size) p-1.5' : 'size-6 p-0.5'}
      fallback={fallback}
    />
  )
}

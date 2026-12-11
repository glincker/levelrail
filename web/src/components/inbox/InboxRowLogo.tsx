import { BellGlassIcon, KeyGlassIcon, RocketGlassIcon } from '@thesvg/ui-react'
import { AppLogo } from '../apps/AppMetaChips'
import { BrandTile } from '../BrandLogoBadge'
import type { InboxEntry } from '../../lib/inboxEntries'
import { engineBrand } from '../../lib/engineBrand'

export function InboxRowLogo({
  entry,
  image,
  engine,
}: {
  entry: InboxEntry
  image?: string
  engine?: string
}) {
  if (engine) {
    return (
      <BrandTile
        name={engineBrand(engine) ?? engine}
        label={engine}
        size="sm"
      />
    )
  }
  if (image) return <AppLogo image={image} />
  const Icon =
    entry.action?.type === 'signIn'
      ? KeyGlassIcon
      : entry.kind === 'upgrade'
        ? RocketGlassIcon
        : BellGlassIcon
  return (
    <span className="flex size-8 items-center justify-center rounded-lg bg-muted text-muted-foreground">
      <Icon className="size-5" aria-hidden="true" />
    </span>
  )
}

// ref: 974908321daf

import { useTranslation } from 'react-i18next'
import { LockGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { cn } from '@/lib/utils'
import { formatRelativeTime } from '@/lib/relativeTime'
import type { GrantTier } from '../../../queries/cloudflareGrants'
import type { CloudflareZone } from '../../../queries/cloudflareZones'
import { daysLeft, EXPIRY_WARN_DAYS, flatKey, scopeLabel } from './grantModel'

// Neutral shades only: the tier word carries the meaning, not the colour.
const TIER_CLASS: Record<GrantTier, string> = {
  read: 'bg-muted text-muted-foreground',
  write: 'bg-secondary text-secondary-foreground',
  'write:sensitive': 'bg-foreground text-background',
}

const TIER_KEY: Record<GrantTier, string> = {
  read: 'read',
  write: 'write',
  'write:sensitive': 'sensitive',
}

export function ScopeChip({
  scope,
  zones,
}: Readonly<{ scope: string; zones: CloudflareZone[] }>) {
  const { t } = useTranslation('cloudflareHub')
  return <Badge variant="outline">{scopeLabel(scope, zones, t)}</Badge>
}

export function ActionChip({
  name,
  tier,
}: Readonly<{ name: string; tier: GrantTier }>) {
  const { t } = useTranslation('cloudflareHub')
  return (
    <Badge variant="muted" className={cn(TIER_CLASS[tier])}>
      {t(`grants.action.${flatKey(name)}`, { defaultValue: name })}
      <span className="opacity-70">
        {t(`grants.tier.${TIER_KEY[tier]}`, { defaultValue: tier })}
      </span>
    </Badge>
  )
}

export function LockedChip({ name }: Readonly<{ name: string }>) {
  const { t } = useTranslation('cloudflareHub')
  const key = flatKey(name)
  const label = t(`grants.action.${key}`, { defaultValue: name })
  return (
    <Badge variant="muted">
      <LockGlassIcon aria-hidden="true" />
      {label}
      <span className="opacity-70">
        {t(`grants.locked.${key}`, {
          defaultValue: t('grants.locked.default'),
        })}
      </span>
    </Badge>
  )
}

export function ExpiryChip({
  expiresAt,
  now,
}: Readonly<{ expiresAt: string | null; now: number }>) {
  const { t } = useTranslation('cloudflareHub')
  if (expiresAt === null) {
    return <Badge variant="muted">{t('grants.expiry.never')}</Badge>
  }
  const left = daysLeft(expiresAt, now)
  if (left <= 0) {
    return <Badge variant="destructive">{t('grants.expiry.expired')}</Badge>
  }
  return (
    <Badge variant={left < EXPIRY_WARN_DAYS ? 'warning' : 'muted'}>
      {t('grants.expiry.in', { when: formatRelativeTime(expiresAt, now) })}
    </Badge>
  )
}

// ref: edaf72b84517

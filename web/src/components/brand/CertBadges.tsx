import { useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import {
  BanGlassIcon,
  CircleCheckGlassIcon,
  CircleXGlassIcon,
  ClockGlassIcon,
  GlobeGlassIcon,
  KeyGlassIcon,
  ServerGlassIcon,
  ShieldCheckGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { cn } from '@/lib/utils'
import { humanizeSlug } from './brandRegistry'
import { certLifecycle, type CertLifecycle } from './certLifecycle'

export type CertType = 'universal' | 'advanced' | 'origin' | 'edge' | 'custom'

type BadgeVariant = 'info' | 'accent' | 'default' | 'outline' | 'muted'

const TYPE_META: Record<CertType, { variant: BadgeVariant; icon: ReactNode }> =
  {
    universal: { variant: 'info', icon: <GlobeGlassIcon /> },
    advanced: { variant: 'accent', icon: <ShieldCheckGlassIcon /> },
    origin: { variant: 'default', icon: <ServerGlassIcon /> },
    edge: { variant: 'outline', icon: <GlobeGlassIcon /> },
    custom: { variant: 'muted', icon: <KeyGlassIcon /> },
  }

export function CertTypeBadge({ type }: Readonly<{ type: CertType }>) {
  const { t } = useTranslation('https')
  const meta = TYPE_META[type]
  return (
    <Badge variant={meta.variant}>
      {meta.icon}
      {t(`certBadge.type.${type}`)}
    </Badge>
  )
}

const STATUS_VARIANT = {
  active: 'success',
  pending: 'info',
  expiring: 'warning',
  expired: 'destructive',
  revoked: 'destructive',
  other: 'muted',
} as const

const STATUS_ICON: Record<CertLifecycle, ReactNode> = {
  active: <CircleCheckGlassIcon />,
  pending: <ClockGlassIcon />,
  expiring: <TriangleAlertGlassIcon />,
  expired: <CircleXGlassIcon />,
  revoked: <BanGlassIcon />,
  other: <ClockGlassIcon />,
}

// Icon and text carry the state, so colour is never the only signal.
export function CertStatusBadge({
  status,
  expiresAt,
  warnDays,
}: Readonly<{ status: string; expiresAt?: string; warnDays: number }>) {
  const { t } = useTranslation('https')
  const { state, days } = certLifecycle(status, expiresAt, warnDays)
  let label = humanizeSlug(status)
  if (state === 'expiring') label = t('certBadge.status.expiresIn', { days })
  else if (state !== 'other') label = t(`certBadge.status.${state}`)
  return (
    <Badge variant={STATUS_VARIANT[state]}>
      {STATUS_ICON[state]}
      {label}
    </Badge>
  )
}

const BAR_TONE: Record<CertLifecycle, string> = {
  active:
    '[&::-webkit-progress-value]:bg-tone-success [&::-moz-progress-bar]:bg-tone-success',
  pending:
    '[&::-webkit-progress-value]:bg-tone-info [&::-moz-progress-bar]:bg-tone-info',
  expiring:
    '[&::-webkit-progress-value]:bg-tone-warning [&::-moz-progress-bar]:bg-tone-warning',
  expired:
    '[&::-webkit-progress-value]:bg-tone-danger [&::-moz-progress-bar]:bg-tone-danger',
  revoked:
    '[&::-webkit-progress-value]:bg-tone-danger [&::-moz-progress-bar]:bg-tone-danger',
  other:
    '[&::-webkit-progress-value]:bg-muted-foreground [&::-moz-progress-bar]:bg-muted-foreground',
}

// Share of the validity window still left; hidden when the start is unknown.
export function ValidityBar({
  notBefore,
  notAfter,
  state,
  className,
}: Readonly<{
  notBefore?: string
  notAfter?: string
  state: CertLifecycle
  className?: string
}>) {
  const { t } = useTranslation('https')
  const [now] = useState(() => Date.now())
  const from = notBefore ? new Date(notBefore).getTime() : Number.NaN
  const to = notAfter ? new Date(notAfter).getTime() : Number.NaN
  if (Number.isNaN(from) || Number.isNaN(to) || to <= from) return null
  const left = Math.min(1, Math.max(0, (to - now) / (to - from)))
  const pct = Math.round(left * 100)
  return (
    <progress
      value={pct}
      max={100}
      aria-label={t('certBadge.validity', { percent: pct })}
      className={cn(
        'h-1 w-16 appearance-none overflow-hidden rounded-full [&::-moz-progress-bar]:rounded-full [&::-webkit-progress-bar]:bg-muted [&::-webkit-progress-value]:rounded-full',
        BAR_TONE[state],
        className,
      )}
    />
  )
}

// ref: 44b46cd3c68f

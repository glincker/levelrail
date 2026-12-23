import { useTranslation } from 'react-i18next'
import { CertificateGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { BrandBadge } from '../brand/BrandBadge'
import { issuerBrandSlug, type CertBadge } from '../../lib/certHub'
import { TruncatedText } from '@/components/ui/TruncatedText'

const VARIANT = {
  danger: 'destructive',
  warning: 'warning',
  info: 'info',
  muted: 'muted',
  success: 'success',
} as const

/** Detected-type and state badges for one certificate, each with a plain hint. */
export function CertHubBadges({
  badges,
  max,
}: {
  badges: readonly CertBadge[]
  max?: number
}) {
  const { t } = useTranslation('https')
  const shown = max === undefined ? badges : badges.slice(0, max)
  const rest = badges.length - shown.length
  return (
    <span className="flex min-w-0 flex-wrap items-center gap-1">
      {shown.map((b) => (
        <Badge
          key={b.id}
          variant={VARIANT[b.tone]}
          title={t(`certHub.badge.${b.id}Hint`)}
          data-testid={`cert-badge-${b.id}`}
        >
          {t(`certHub.badge.${b.id}`)}
        </Badge>
      ))}
      {rest > 0 ? <Badge variant="outline">+{rest}</Badge> : null}
    </span>
  )
}

/** The issuing CA's logo when the issuer names a known CA, a neutral mark otherwise. */
export function IssuerLogo({
  issuer,
  kind,
  withName = false,
}: {
  issuer?: string
  kind?: string
  withName?: boolean
}) {
  const { t } = useTranslation('https')
  const slug = issuerBrandSlug(issuer, kind)
  if (slug) return <BrandBadge slug={slug} size="xs" logoOnly={!withName} />
  const label = issuer || t('certHub.unknownIssuer')
  return (
    <span
      className="inline-flex min-w-0 items-center gap-1.5 text-xs"
      title={label}
    >
      <span className="inline-flex size-5 shrink-0 items-center justify-center rounded-md bg-muted text-muted-foreground">
        <CertificateGlassIcon size="0.9em" aria-hidden="true" />
      </span>
      {withName ? (
        <TruncatedText as="span" text={label} className="truncate" />
      ) : (
        <span className="sr-only">{label}</span>
      )}
    </span>
  )
}

// ref: 56739f936d42

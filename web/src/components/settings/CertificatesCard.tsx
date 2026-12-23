import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  CircleAlertGlassIcon,
  CircleCheckGlassIcon,
  CircleXGlassIcon,
  ShieldCheckGlassIcon,
} from '@thesvg/ui-react'
import { EmptyState } from '@/components/ui/empty-state'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { useCertificates } from '@/queries/certificates'
import type { CertificateStatus } from '@/queries/certificates'
import { TruncatedText } from '@/components/ui/TruncatedText'

// certStatusMeta maps internal/api/certificates.go's three Status
// values to a Badge variant and label. No fourth "renewal failed" state:
// this codebase's TLS automation only drives Caddy's offline internal
// issuer today (real ACME is a separate, still-open gap), so expiry is
// the one honest signal the backend actually has, see
// queries/certificates.ts's own CertificateStatus doc comment.
const certStatusMeta: Record<
  CertificateStatus['status'],
  {
    label: 'healthy' | 'expiringSoon' | 'expired'
    variant: 'success' | 'warning' | 'destructive'
  }
> = {
  healthy: { label: 'healthy', variant: 'success' },
  expiring_soon: { label: 'expiringSoon', variant: 'warning' },
  expired: { label: 'expired', variant: 'destructive' },
}

function CertificateRow({ cert }: { cert: CertificateStatus }) {
  // Deliberately no "N days left" countdown here: computing that needs
  // Date.now() at render time, which react-hooks/purity flags as an
  // impure render call (the "now" it captures would silently go stale
  // between renders anyway). The absolute date plus the badge's
  // healthy/expiring_soon/expired state already carries the same
  // information without it.
  const { t } = useTranslation('settingsSections')
  const notAfter = new Date(cert.not_after)
  const meta = certStatusMeta[cert.status]
  const StatusIcon =
    cert.status === 'healthy'
      ? CircleCheckGlassIcon
      : cert.status === 'expiring_soon'
        ? CircleAlertGlassIcon
        : CircleXGlassIcon

  return (
    <div className="flex flex-wrap items-center justify-between gap-3 py-3 text-sm">
      <div className="min-w-0">
        <TruncatedText
          as="p"
          text={cert.domain}
          className="truncate font-medium text-foreground"
        />
        <p className="text-sm text-muted-foreground">
          {t(
            cert.status === 'expired'
              ? 'general.sections.certificates.expiredOn'
              : 'general.sections.certificates.expiresOn',
            { date: notAfter.toLocaleDateString() },
          )}
        </p>
      </div>
      <Badge variant={meta.variant}>
        <StatusIcon size="1.4em" aria-hidden="true" />
        {t(`general.sections.certificates.${meta.label}`)}
      </Badge>
    </div>
  )
}

/** Links to the certificate center, which owns renewal and custom uploads. */
export function ManageCertificatesButton() {
  const { t } = useTranslation('settingsSections')
  return (
    <Button
      type="button"
      variant="outline"
      size="sm"
      nativeButton={false}
      render={<Link to="/domains/certificates" />}
    >
      {t('general.sections.certificates.manage')}
    </Button>
  )
}

/** Read-only list, so a failing certificate is seen before visitors see it. */
export function CertificatesCard() {
  const { t } = useTranslation('settingsSections')
  const { data: certificates } = useCertificates()
  if (certificates.length === 0) {
    return (
      <EmptyState
        compact
        icon={<ShieldCheckGlassIcon className="size-5" />}
        title={t('general.sections.certificates.none')}
      />
    )
  }
  return (
    <div className="divide-y divide-border px-4 py-1">
      {certificates.map((cert) => (
        <CertificateRow key={cert.domain} cert={cert} />
      ))}
    </div>
  )
}

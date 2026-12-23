import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  CircleAlertGlassIcon,
  CircleCheckGlassIcon,
  CircleXGlassIcon,
  ShieldCheckGlassIcon,
} from '@thesvg/ui-react'
import {
  Card,
  CardContent,
  CardHeader,
  CardTitle,
  CardDescription,
  CardAction,
} from '@/components/ui/card'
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
    <div className="flex flex-wrap items-center justify-between gap-3 py-2 text-sm">
      <div className="min-w-0">
        <TruncatedText
          as="p"
          text={cert.domain}
          className="truncate font-medium text-foreground"
        />
        <p className="text-xs text-muted-foreground">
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

// CertificatesCard is a passive summary only: for renewing a certificate
// now or uploading a custom one, this links to domains/certificates.tsx
// (the certificate center), which owns those actions. This project
// treats "a cert renewal fails silently at 3am" as its central risk;
// this card is the glanceable surface that makes an at-risk certificate
// visible before that happens.
export function CertificatesCard({
  embedded = false,
}: {
  /** Drops the card chrome and header when a settings section already supplies them. */
  embedded?: boolean
}) {
  const { t } = useTranslation('settingsSections')
  const { data: certificates } = useCertificates()

  const manage = (
    <Button
      type="button"
      variant="outline"
      size="sm"
      render={<Link to="/domains/certificates" />}
    >
      {t('general.sections.certificates.manage')}
    </Button>
  )
  const list =
    certificates.length === 0 ? (
      <EmptyState
        compact
        icon={<ShieldCheckGlassIcon className="size-5" />}
        title={t('general.sections.certificates.none')}
      />
    ) : (
      certificates.map((cert) => (
        <CertificateRow key={cert.domain} cert={cert} />
      ))
    )

  if (embedded) {
    return (
      <div className="space-y-1 px-4 py-3">
        <div className="flex justify-end">{manage}</div>
        <div
          className={certificates.length > 0 ? 'divide-y divide-border' : ''}
        >
          {list}
        </div>
      </div>
    )
  }

  return (
    <Card>
      <CardHeader>
        <div className="flex items-center gap-3">
          <div className="flex size-8 shrink-0 items-center justify-center rounded-lg bg-muted text-muted-foreground">
            <ShieldCheckGlassIcon
              className="size-5 text-tone-success"
              aria-hidden="true"
            />
          </div>
          <div>
            <CardTitle>TLS certificates</CardTitle>
            <CardDescription>
              Automatic HTTPS certificate status per domain.
            </CardDescription>
          </div>
        </div>
        <CardAction>{manage}</CardAction>
      </CardHeader>
      <CardContent
        className={certificates.length > 0 ? 'divide-y divide-border' : ''}
      >
        {list}
      </CardContent>
    </Card>
  )
}

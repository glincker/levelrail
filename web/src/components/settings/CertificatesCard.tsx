import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  CircleAlertGlassIcon,
  CircleCheckGlassIcon,
  ShieldCheckGlassIcon,
} from '@thesvg/ui-react'
import {
  Card,
  CardHeader,
  CardTitle,
  CardDescription,
  CardAction,
} from '@/components/ui/card'
import { Button } from '@/components/ui/button'
import { useCertificates } from '@/queries/certificates'

// A one line state only: the certificate list and its actions live on
// /domains/certificates, so there is a single full view to keep accurate.
export function CertificatesCard({
  embedded = false,
}: {
  /** Drops the card chrome and header when a settings section already supplies them. */
  embedded?: boolean
}) {
  const { t } = useTranslation('settingsSections')
  const { data: certificates } = useCertificates()
  const total = certificates.length
  const atRisk = certificates.filter((c) => c.status !== 'healthy').length
  const StateIcon =
    atRisk > 0
      ? CircleAlertGlassIcon
      : total > 0
        ? CircleCheckGlassIcon
        : ShieldCheckGlassIcon
  const state =
    total === 0
      ? t('general.sections.certificates.none')
      : atRisk > 0
        ? t('general.sections.certificates.attention', { count: atRisk })
        : t('general.sections.certificates.summary', { healthy: total, total })

  const manage = (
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
  const icon = (
    <StateIcon
      className={
        atRisk > 0
          ? 'size-4 shrink-0 text-tone-warning'
          : total > 0
            ? 'size-4 shrink-0 text-tone-success'
            : 'size-4 shrink-0 text-muted-foreground'
      }
      aria-hidden="true"
    />
  )

  if (embedded) {
    return (
      <div className="flex flex-wrap items-center justify-between gap-3 px-4 py-3">
        <p className="flex items-center gap-2 text-sm text-foreground">
          {icon}
          {state}
        </p>
        {manage}
      </div>
    )
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('general.sections.certificates.title')}</CardTitle>
        <CardDescription className="flex items-center gap-2">
          {icon}
          {state}
        </CardDescription>
        <CardAction>{manage}</CardAction>
      </CardHeader>
    </Card>
  )
}

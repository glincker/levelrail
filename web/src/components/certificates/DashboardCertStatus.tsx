import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Card, CardContent } from '@/components/ui/card'
import { cn } from '@/lib/utils'
import { httpsStatusQueryOptions } from '../../queries/httpsStatus'
import type { DashboardCertSource } from '../../queries/httpsStatus'
import { ownCertsQueryOptions } from '../../queries/tlsLibrary'
import { DashboardCertAction } from './DashboardCertAction'

const SOURCE_TONE: Record<DashboardCertSource, string> = {
  own_certificate: 'bg-tone-success/15 text-tone-success',
  app_upload: 'bg-tone-success/15 text-tone-success',
  automatic: 'bg-muted text-foreground',
  internal_ca: 'bg-tone-warning/15 text-tone-warning',
}

// DashboardCertStatus shows what serves the dashboard host and offers an
// uploaded certificate for it with one click.
export function DashboardCertStatus() {
  const { t } = useTranslation('ownCerts')
  const { data: status } = useQuery(httpsStatusQueryOptions())
  const { data: list } = useQuery(ownCertsQueryOptions())
  const certs = (list?.items ?? []).filter(
    (c) => !c.expired && c.status === 'active',
  )
  if (!status || (certs.length === 0 && !status.own_cert)) return null
  const source = status.source
  const suggestion = status.own_cert_suggestion
  const other = suggestion
    ? undefined
    : certs.find((c) => c.id !== status.own_cert?.cert_id)
  return (
    <Card>
      <CardContent className="flex flex-wrap items-center gap-3 py-3">
        <span className="text-sm font-medium">{t('dashboard.heading')}</span>
        {status.domain ? (
          <span className="font-mono text-xs text-muted-foreground">
            {status.domain}
          </span>
        ) : null}
        {source ? (
          <span
            className={cn(
              'rounded-full px-2 py-0.5 text-xs font-medium',
              SOURCE_TONE[source],
            )}
          >
            {status.own_cert
              ? t('dashboard.sourceOwnNamed', {
                  name: status.own_cert.cert_name,
                })
              : t(`dashboard.source.${source}`)}
          </span>
        ) : (
          <span className="rounded-full bg-muted px-2 py-0.5 text-xs">
            {t('dashboard.source.none')}
          </span>
        )}
        <span className="ml-auto flex items-center gap-2">
          {suggestion ? (
            <DashboardCertAction
              certId={suggestion.cert_id}
              certName={suggestion.cert_name}
              suggestedDomain={suggestion.domain}
              variant="default"
              label={t('dashboard.useSuggested', {
                name: suggestion.cert_name,
                domain: suggestion.domain,
              })}
            />
          ) : other ? (
            <DashboardCertAction
              certId={other.id}
              certName={other.name}
              suggestedDomain={status.domain}
              label={t('dashboard.useMine')}
            />
          ) : null}
        </span>
      </CardContent>
    </Card>
  )
}

// ref: 7641df664ccd

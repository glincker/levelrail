import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { XGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { LoadError } from '@/components/LoadError'
import { cn } from '@/lib/utils'
import { httpsStatusQueryOptions } from '../../queries/httpsStatus'
import type {
  DashboardCertRef,
  DashboardCertSource,
} from '../../queries/httpsStatus'
import { ownCertsQueryOptions } from '../../queries/tlsLibrary'
import { usePersistedFlag } from '../../hooks/usePersistedFlag'
import { DashboardCertAction } from './DashboardCertAction'

const SOURCE_TONE: Record<DashboardCertSource, string> = {
  own_certificate: 'bg-tone-success/15 text-tone-success',
  app_upload: 'bg-tone-success/15 text-tone-success',
  automatic: 'bg-muted text-foreground',
  internal_ca: 'bg-tone-warning/15 text-tone-warning',
}

// SuggestedCert is the one-click offer; a dismissal is kept per browser and
// per offer, so a new certificate or host is offered again.
function SuggestedCert({ suggestion }: { suggestion: DashboardCertRef }) {
  const { t } = useTranslation('ownCerts')
  const [dismissed, setDismissed] = usePersistedFlag(
    `lr.dashCertOffer.${suggestion.cert_id}.${suggestion.domain}`,
  )
  if (dismissed) return null
  return (
    <>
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
      <Button
        size="icon-sm"
        variant="ghost"
        aria-label={t('dashboard.dismiss')}
        onClick={() => {
          setDismissed(true)
        }}
      >
        <XGlassIcon size="1em" aria-hidden="true" />
      </Button>
    </>
  )
}

// DashboardCertStatus shows what serves the dashboard host and offers an
// uploaded certificate for it with one click.
export function DashboardCertStatus() {
  const { t } = useTranslation('ownCerts')
  const statusQuery = useQuery(httpsStatusQueryOptions())
  const listQuery = useQuery(ownCertsQueryOptions())
  const status = statusQuery.data
  const list = listQuery.data
  const certs = (list?.items ?? []).filter(
    (c) => !c.expired && c.status === 'active',
  )
  const failed = [statusQuery, listQuery].filter((q) => q.error && !q.data)
  if (failed.length > 0)
    return (
      <Card size="sm">
        <CardContent>
          <LoadError
            title={t('dashboard.heading')}
            error={failed[0]?.error}
            onRetry={() => {
              for (const q of failed) void q.refetch()
            }}
          />
        </CardContent>
      </Card>
    )
  if (!status) return null
  const source = status.source
  const plainHTTP =
    !status.own_cert && (status.dashboard_url ?? '').startsWith('http://')
  if (
    certs.length === 0 &&
    !status.own_cert &&
    source !== 'internal_ca' &&
    !plainHTTP
  )
    return null
  const suggestion = status.own_cert_suggestion
  const other = suggestion
    ? undefined
    : certs.find((c) => c.id !== status.own_cert?.cert_id)
  return (
    <Card size="sm">
      <CardContent className="flex flex-wrap items-center gap-x-3 gap-y-2">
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
            <SuggestedCert
              key={`${suggestion.cert_id}.${suggestion.domain}`}
              suggestion={suggestion}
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
        {!status.own_cert && (source === 'internal_ca' || plainHTTP) ? (
          <p className="basis-full text-xs text-muted-foreground">
            {plainHTTP ? t('dashboard.plainHttp') : t('dashboard.internalCa')}{' '}
            <Link
              to="/domains/certificates"
              className="text-primary hover:underline"
            >
              {t('dashboard.addCert')}
            </Link>
          </p>
        ) : null}
      </CardContent>
    </Card>
  )
}

// ref: 7641df664ccd

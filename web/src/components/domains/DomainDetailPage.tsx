import { Summary } from '@/components/ui/summary'
import { Link } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ChevronRightGlassIcon, RefreshCwGlassIcon } from '@thesvg/ui-react'
import { cn } from '@/lib/utils'
import { CARD_SURFACE } from '@/components/ui/card'
import { Badge, type badgeVariants } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import type { VariantProps } from 'class-variance-authority'
import { certTruth } from '../../lib/certTruth'
import { proxyCertTrusted } from '../../lib/dnsPill'
import { useAbilities } from '../../hooks/useAbilities'
import {
  certificatesQueryOptions,
  useStoredCertTrusted,
} from '../../queries/certificates'
import { trafficDetailQueryOptions } from '../../queries/trafficDetail'
import { DomainDnsRecordsControl } from '../DomainDnsRecordsControl'
import { DomainDnsFix } from '../dns/DomainDnsFix'
import { AuthorityCard } from '../dns/AuthorityCard'
import { DomainRedirectControl } from '../DomainRedirectControl'
import { DomainTLSCertControl } from '../DomainTLSCertControl'

import { GetCertificateButton } from '../GetCertificateButton'
import { ProxyDomainStatus } from '../ProxyDomainStatus'
import {
  DangerZone,
  DetailCard,
  DnsRecordCard,
  ResolverChips,
  TestItRow,
} from './DomainDetailParts'
import { pageState, type PageState } from './domainDetailModel'
import {
  allStepsDone,
  dnsPointsHere,
  readinessSteps,
  type ReadinessInput,
} from './domainReadiness'
import { DomainTlsPolicyRow } from './DomainTlsPolicyRow'
import { DomainReadinessSteps } from './DomainReadinessSteps'
import { DomainRollbackStrip } from './DomainRollbackStrip'
import { DeliveryCard, ProtectionCard } from './DomainSettingsCards'
import { CompactSettingsProvider } from './compactSettings'
import { DomainServingPath } from './DomainServingPath'
import { DomainUptimeCard } from './DomainUptimeCard'
import { useDomainCheckState } from './useDomainCheckState'
import { useRecheckCountdown } from './useRecheckCountdown'
import { ClipReveal } from '@/components/ui/ClipReveal'

const STATE_VARIANT: Record<
  PageState,
  VariantProps<typeof badgeVariants>['variant']
> = {
  live: 'success',
  waitingDns: 'warning',
  wrongDns: 'destructive',
  certFailed: 'destructive',
  issuing: 'info',
  starting: 'info',
}

// Settings for one domain as a full page: what to do on the left, options on the right.
export function DomainDetailPage({
  appName,
  domain,
}: {
  appName: string
  domain: string
}) {
  const { t } = useTranslation('domains')
  const { role, can } = useAbilities()
  const canDeploy = can('deploy')
  const { data, isFetching, onRefetch, proxyRow } = useDomainCheckState(
    appName,
    domain,
  )
  const { data: certs } = useQuery(certificatesQueryOptions())
  const cert = certs?.find((c) => c.domain === domain)
  const { data: traffic } = useQuery(trafficDetailQueryOptions(appName, '1h'))
  const slowUpstream = traffic?.slow_upstream
  const storedTrusted = useStoredCertTrusted(domain, data?.tls_owner)
  const certTrusted =
    proxyCertTrusted(proxyRow, data?.proxy_certificate) ||
    (!proxyRow && storedTrusted)
  const input: ReadinessInput | undefined = data && {
    status: data.status,
    verdict: data.verdict,
    tlsOwner: data.tls_owner,
    hasAcmeFailure: Boolean(data.acme_failure),
    certTrusted,
    proxyCertificate: data.proxy_certificate,
    proxyRow,
    route: data.route,
  }
  const state = input ? pageState(input) : undefined
  const live = state === 'live'
  const left = useRecheckCountdown({
    active: Boolean(input) && !live && !isFetching,
    resetKey: data?.checked_at,
    onFire: onRefetch,
  })
  const steps = input ? readinessSteps(input) : []
  const dnsOk = input ? dnsPointsHere(input) : false
  const expiresAt = cert?.not_after ?? data?.proxy_certificate?.not_after
  const needsRealCert = certTruth(cert).wantsRealCert && !proxyRow

  return (
    <div className="space-y-4">
      <nav aria-label={t('detail.breadcrumb')}>
        <ol className="flex flex-wrap items-center gap-1 text-sm">
          <li>
            <Link
              to="/apps/$name/domains"
              params={{ name: appName }}
              className="text-muted-foreground hover:text-foreground"
            >
              {t('detail.back')}
            </Link>
          </li>
          <ChevronRightGlassIcon
            className="size-4.5 text-muted-foreground/50"
            aria-hidden="true"
          />
          <li aria-current="page" className="font-mono text-foreground">
            {domain}
          </li>
        </ol>
      </nav>

      {slowUpstream ? (
        <p role="status" className={cn(CARD_SURFACE, 'px-4 py-2 text-sm')}>
          {t('detail.slowUpstream', { ms: Math.round(slowUpstream.p95_ms) })}{' '}
          <Link
            to="/apps/$name/traffic"
            params={{ name: appName }}
            className="underline"
          >
            {t('detail.slowUpstreamLink')}
          </Link>
        </p>
      ) : null}

      <header
        className={cn(
          CARD_SURFACE,
          'sticky top-2 z-10 flex flex-wrap items-center justify-between gap-x-4 gap-y-2 px-4 py-3',
        )}
      >
        <div className="min-w-0">
          <h1 className="truncate font-mono text-base font-semibold">
            <ClipReveal text={domain} />
            {domain}
          </h1>
          <p className="text-xs text-muted-foreground">
            {t('detail.description', { app: appName })}{' '}
            <Link
              to="/domains/$domain"
              params={{ domain }}
              search={{ app: appName }}
              className="underline"
            >
              {t('detail.allSettings')}
            </Link>
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-3" aria-live="polite">
          {state ? (
            <Badge variant={STATE_VARIANT[state]} className="text-sm">
              {t(`detail.state.${state}`)}
            </Badge>
          ) : (
            <Badge variant="muted">{t('page.dns.checking')}</Badge>
          )}
          {live || !input ? null : (
            <span className="text-xs text-muted-foreground">
              {isFetching
                ? t('dnsCheck.checking')
                : t('readiness.countdown', { seconds: left })}
            </span>
          )}
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={onRefetch}
            disabled={isFetching}
          >
            <RefreshCwGlassIcon
              className={
                isFetching
                  ? 'animate-spin motion-reduce:animate-none'
                  : undefined
              }
              aria-hidden="true"
            />
            {t('readiness.checkNow')}
          </Button>
        </div>
      </header>

      {role !== null && !canDeploy ? (
        <p className="text-sm text-muted-foreground">{t('readOnlyNotice')}</p>
      ) : null}

      <DomainServingPath appName={appName} />

      {data && input ? (
        <DetailCard title={t('readiness.title')}>
          <DomainReadinessSteps
            domain={domain}
            proxyRow={proxyRow}
            authoritative={data.authoritative}
            localStale={data.local_stale}
            checkedAt={data.checked_at}
            isFetching={isFetching}
            onRefetch={onRefetch}
            input={input}
            showControls={false}
            merged
            expiresAt={expiresAt}
          />
          {allStepsDone(steps) ? <TestItRow domain={domain} /> : null}
        </DetailCard>
      ) : null}

      <div className="grid items-start gap-4 lg:grid-cols-2">
        <div className="min-w-0 space-y-4">
          <DetailCard title={t('detail.routing')}>
            {data && input && !dnsOk ? (
              <>
                <DomainDnsFix
                  app={appName}
                  domain={domain}
                  onFixed={onRefetch}
                />
                <DnsRecordCard domain={domain} data={data} />
              </>
            ) : null}
            <DomainRollbackStrip domain={domain} />
            <ProxyDomainStatus appName={appName} domain={domain} />
            <details open={!dnsOk} className="text-sm">
              <Summary className="rounded-sm font-medium text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none">
                {t('detail.dnsDetails')}
              </Summary>
              <div className="mt-2 space-y-3">
                {data && !dnsOk ? <ResolverChips data={data} /> : null}
                <CompactSettingsProvider value>
                  <DomainDnsRecordsControl appName={appName} domain={domain} />
                </CompactSettingsProvider>
              </div>
            </details>
          </DetailCard>
          <fieldset
            disabled={!canDeploy}
            className="m-0 min-w-0 space-y-4 border-0 p-0"
          >
            <CompactSettingsProvider value>
              <DetailCard title={t('detail.redirect')}>
                <DomainRedirectControl appName={appName} domain={domain} />
              </DetailCard>
              <DetailCard title={t('detail.tls')}>
                <DomainTlsPolicyRow />
                {needsRealCert ? (
                  <GetCertificateButton domain={domain} />
                ) : null}
                <DomainTLSCertControl appName={appName} domain={domain} />
              </DetailCard>
            </CompactSettingsProvider>
          </fieldset>
        </div>
        <div className="min-w-0 space-y-4">
          <fieldset
            disabled={!canDeploy}
            className="m-0 min-w-0 space-y-4 border-0 p-0"
          >
            <ProtectionCard appName={appName} domain={domain} />
          </fieldset>
          <DomainUptimeCard domain={domain} />
          <AuthorityCard domain={domain} />
          <DeliveryCard
            appName={appName}
            domain={domain}
            disabled={!canDeploy}
          />
          <DangerZone appName={appName} domain={domain} />
        </div>
      </div>
    </div>
  )
}

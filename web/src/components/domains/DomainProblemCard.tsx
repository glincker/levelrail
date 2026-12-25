import { lazy, Suspense, useState, type ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { CircleAlertGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { CopyButton } from '@/components/ui/copy-button'
import { Summary } from '@/components/ui/summary'
import { useCloudflareConnected } from '../../hooks/useCloudflareSource'
import { inZones, suggestInZone } from '../../lib/closestZone'
import { dnsRecordOptions } from '../../lib/dnsRecordOptions'
import { DnsConnectPopover } from '../dns/DnsConnectPopover'
import { DomainDnsFix } from '../dns/DomainDnsFix'
import {
  useDnsFixAvailable,
  useDnsFixNoProvider,
} from '../dns/useDnsFixAvailable'
import { providerLabel } from '../dns/dnsSetup'
import { useCloudflareZones } from '../../queries/cloudflareZones'
import type { DomainCheckResult } from '../../queries/domainCheck'
import { ServerAddressUnset } from '../DomainDnsCheck'
import { detectDnsProvider } from '../../queries/domainDns'
import { zoneLookupQueryOptions } from '../../queries/domainReach'
import { DomainWatchChip } from './DomainWatchChip'

const PublishDialog = lazy(() => import('../tunnelPublish/PublishDialog'))

/** One status and one next step for a domain that does not work yet; the rest is under Details. */
export function DomainProblemCard({
  appName,
  domain,
  data,
  isFetching,
  onRefetch,
  onUseDomain,
  children,
}: {
  appName: string
  domain: string
  data: DomainCheckResult
  isFetching: boolean
  onRefetch: () => void
  onUseDomain?: (next: string) => void
  children: ReactNode
}) {
  const { t } = useTranslation('domainReach')
  const tunnel = useCloudflareConnected()
  const cfZones = useCloudflareZones(tunnel).data?.zones ?? []
  const lookup = useQuery(zoneLookupQueryOptions(domain)).data
  const [publishing, setPublishing] = useState(false)
  const zones = [...cfZones.map((z) => z.name), ...(lookup?.zones ?? [])]
  // Same key as the DNS wizard, so connecting an account refreshes both.
  const det = useQuery({
    queryKey: ['dns-setup', 'detect', domain],
    queryFn: () => detectDnsProvider(domain),
    staleTime: 60_000,
    retry: false,
  }).data
  // A connected account holding the zone beats every manual instruction.
  const available = useDnsFixAvailable(appName, domain)
  // Detection can see the zone while nothing can write its records.
  const noProvider = useDnsFixNoProvider(appName, domain)
  const fixable = available && !noProvider
  // Publishing needs the hostname inside a zone of the tunnel's own account.
  const publishable =
    tunnel &&
    inZones(
      domain,
      cfZones.map((z) => z.name),
    )
  const nameservers = det?.nameservers ?? []
  const elsewhere =
    !publishable &&
    !lookup?.found &&
    !!det?.zone &&
    !det.connected &&
    nameservers.length > 0
  const host =
    det?.provider && det.provider !== 'manual'
      ? providerLabel(det.provider)
      : (nameservers[0] ?? '')
  const nearby = lookup?.found ? null : suggestInZone(domain, zones)
  // A name with real DNS elsewhere is not a typo; keep the suggestion in Details.
  const suggestion = elsewhere ? null : nearby
  const record = dnsRecordOptions(data)[0]

  const checkNow = (
    <Button type="button" disabled={isFetching} onClick={onRefetch}>
      {isFetching ? t('check.running') : t('problem.checkNow')}
    </Button>
  )
  const useNearby =
    nearby && onUseDomain ? (
      <Button
        type="button"
        variant={elsewhere ? 'outline' : 'default'}
        onClick={() => {
          onUseDomain(nearby.domain)
        }}
      >
        {t('problem.use', { domain: nearby.domain })}
      </Button>
    ) : null

  let line: string
  let action: ReactNode
  if (noProvider && det) {
    line = t('fix.noProvider', { ns: 'dnsSetup' })
    action = (
      <DnsConnectPopover provider={det.provider} label={host}>
        {t('connectAction', { ns: 'dnsSetup', provider: host })}
      </DnsConnectPopover>
    )
  } else if (fixable) {
    line = t('problem.fixHint')
    action = null
  } else if (suggestion) {
    line = t('problem.youHave', { zone: suggestion.zone })
    action = useNearby
  } else if (publishable) {
    line = t('problem.publishHint')
    action = (
      <Button
        type="button"
        onClick={() => {
          setPublishing(true)
        }}
      >
        {t('problem.publish')}
      </Button>
    )
  } else if (elsewhere && det.connectable) {
    line = t('problem.otherAccount', { zone: det.zone, provider: host })
    action = (
      <DnsConnectPopover provider={det.provider} label={host}>
        {t('connectAction', { ns: 'dnsSetup', provider: host })}
      </DnsConnectPopover>
    )
  } else {
    line = elsewhere
      ? t('problem.otherHost', { zone: det.zone, provider: host })
      : t('problem.addRecord')
    action = checkNow
  }

  return (
    <div className="space-y-3 rounded-md border border-border bg-muted/30 p-3 text-sm">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="min-w-0 space-y-1">
          <p className="flex items-center gap-2 font-medium">
            <CircleAlertGlassIcon
              className="size-5 shrink-0 text-tone-warning"
              aria-hidden="true"
            />
            {suggestion && !fixable && !noProvider
              ? t('problem.notInZones')
              : elsewhere || noProvider
                ? t('problem.notConnected', { provider: host })
                : data.status === 'resolves_elsewhere'
                  ? t('problem.elsewhere')
                  : t('problem.notResolving')}
          </p>
          <p className="text-muted-foreground">{line}</p>
        </div>
        {action}
      </div>
      {fixable ? (
        <DomainDnsFix
          app={appName}
          domain={domain}
          onFixed={onRefetch}
          fallback={checkNow}
        />
      ) : null}
      {!fixable && !suggestion && !publishable && record ? (
        <p className="flex flex-wrap items-center gap-2 font-mono">
          <span className="font-semibold">{record.type}</span>
          <span className="break-all">{record.value}</span>
          <CopyButton
            value={record.value}
            variant="ghost"
            aria-label={t('forward.copy', { value: record.value })}
          />
        </p>
      ) : null}
      {!fixable && !suggestion && !publishable && !record ? (
        <ServerAddressUnset domain={domain} />
      ) : null}
      <details>
        <Summary className="rounded-sm font-medium focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none">
          {t('problem.details')}
        </Summary>
        <div className="mt-2 space-y-2">
          {elsewhere ? useNearby : null}
          <DomainWatchChip domain={domain} />
          {children}
        </div>
      </details>
      {publishing ? (
        <Suspense fallback={null}>
          <PublishDialog
            app={appName}
            domains={[domain]}
            onClose={() => {
              setPublishing(false)
            }}
          />
        </Suspense>
      ) : null}
    </div>
  )
}

// ref: a8a3d69cd14a

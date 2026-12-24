import { lazy, Suspense, useState, type ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { CircleAlertGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { CopyButton } from '@/components/ui/copy-button'
import { Summary } from '@/components/ui/summary'
import { useCloudflareConnected } from '../../hooks/useCloudflareSource'
import { suggestInZone } from '../../lib/closestZone'
import { dnsRecordOptions } from '../../lib/dnsRecordOptions'
import { useCloudflareZones } from '../../queries/cloudflareZones'
import type { DomainCheckResult } from '../../queries/domainCheck'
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
  const suggestion = lookup?.found ? null : suggestInZone(domain, zones)
  const record = dnsRecordOptions(data)[0]

  let line: string
  let action: ReactNode
  if (suggestion) {
    line = t('problem.youHave', { zone: suggestion.zone })
    action = onUseDomain ? (
      <Button
        type="button"
        onClick={() => {
          onUseDomain(suggestion.domain)
        }}
      >
        {t('problem.use', { domain: suggestion.domain })}
      </Button>
    ) : null
  } else if (tunnel) {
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
  } else {
    line = t('problem.addRecord')
    action = (
      <Button type="button" disabled={isFetching} onClick={onRefetch}>
        {isFetching ? t('check.running') : t('problem.checkNow')}
      </Button>
    )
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
            {suggestion
              ? t('problem.notInZones')
              : data.status === 'resolves_elsewhere'
                ? t('problem.elsewhere')
                : t('problem.notResolving')}
          </p>
          <p className="text-muted-foreground">{line}</p>
        </div>
        {action}
      </div>
      {!suggestion && !tunnel && record ? (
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
      <details>
        <Summary className="rounded-sm font-medium focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none">
          {t('problem.details')}
        </Summary>
        <div className="mt-2 space-y-2">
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

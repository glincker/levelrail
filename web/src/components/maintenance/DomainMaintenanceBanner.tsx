import { Link } from '@tanstack/react-router'
import { useEffect, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Banner } from '@/components/ui/banner'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { domainKeys, domainsQueryOptions } from '../../queries/domains'
import {
  fleetMaintenanceQueryOptions,
  useClearDomainMaintenance,
  type FleetMaintenanceEntry,
} from '../../queries/domainMaintenance'
import { isEnforced } from '../../lib/domainEnforcement'
import { elapsedSince, formatElapsed } from '../../lib/maintenanceElapsed'
import { pollMs } from '@/lib/pollTier'
import { formatDateTime } from '@/lib/formatDate'
import { ClipReveal } from '@/components/ui/ClipReveal'

const MAX_SHOWN = 3
const TICK_MS = 30_000

function useNow(): number {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    const id = setInterval(() => {
      setNow(Date.now())
    }, TICK_MS)
    return () => {
      clearInterval(id)
    }
  }, [])
  return now
}

function DomainRow({
  app,
  domain,
  enforced,
  detail,
  now,
  overdueSeconds,
}: {
  app: string
  domain: string
  enforced: boolean
  detail?: FleetMaintenanceEntry
  now: number
  overdueSeconds: number
}) {
  const { t } = useTranslation('maintenance')
  const queryClient = useQueryClient()
  const clear = useClearDomainMaintenance(app, domain)
  const elapsed = elapsedSince(detail?.started_at, now)
  const endNote = detail?.until
    ? t('domainBanner.endsAt', {
        date: formatDateTime(new Date(detail.until)),
      })
    : detail?.auto_off_at
      ? t('domainBanner.autoOff', {
          date: formatDateTime(new Date(detail.auto_off_at)),
        })
      : t('domainBanner.noEnd')
  const long = overdueSeconds > 0 && (elapsed ?? 0) > overdueSeconds
  const line = [
    enforced ? t('domainBanner.body') : t('domainBanner.bodyNotEnforced'),
    detail && elapsed !== null
      ? t('domainBanner.elapsed', { time: formatElapsed(elapsed) })
      : null,
    detail ? endNote : null,
    detail && long ? t('domainBanner.long') : null,
  ]
    .filter(Boolean)
    .join(' ')
  return (
    <Banner
      variant="warning"
      // Narrow screens drop the actions under the text so words are never cut.
      className="max-sm:flex-wrap max-sm:*:last:w-full max-sm:*:last:pl-9"
      title={
        <span className="block wrap-break-word">
          {enforced
            ? t('domainBanner.title', { domain })
            : t('domainBanner.titleNotEnforced', { domain })}
        </span>
      }
      action={
        <div className="flex items-center gap-2">
          <Button
            size="sm"
            variant="ghost"
            className="text-muted-foreground max-sm:min-h-8"
            render={<Link to="/apps/$name/domains" params={{ name: app }} />}
          >
            {t('domainBanner.manage')}
          </Button>
          <Button
            size="sm"
            variant="outline"
            className="max-sm:min-h-8"
            disabled={clear.isPending}
            onClick={() => {
              clear.mutate(undefined, {
                onSuccess: () => {
                  void queryClient.invalidateQueries({
                    queryKey: domainKeys.all,
                  })
                  toast.add({
                    title: t('domainBanner.ended', { domain }),
                    type: 'success',
                  })
                },
                onError: (err) => {
                  toast.add({ title: err.message, type: 'error' })
                },
              })
            }}
          >
            {clear.isPending ? t('domainBanner.ending') : t('domainBanner.end')}
          </Button>
        </div>
      }
    >
      <p className="sm:truncate">
        <ClipReveal text={line} />
        {line}
      </p>
    </Banner>
  )
}

// Sticky for as long as any domain is in maintenance mode: it cannot be
// dismissed, so an operator never leaves a site down by accident.
export function DomainMaintenanceBanner() {
  const { t } = useTranslation('maintenance')
  const { data } = useQuery({
    ...domainsQueryOptions(),
    refetchInterval: pollMs('idle'),
  })
  const active = (data ?? []).filter((d) => d.maintenance_enabled)
  // Details only decorate rows, so with no domain in maintenance the read is skipped.
  const { data: fleet } = useQuery({
    ...fleetMaintenanceQueryOptions(),
    enabled: active.length > 0,
  })
  const now = useNow()
  if (active.length === 0) return null
  return (
    <div className="flex flex-col gap-1 px-4 py-1 md:px-6">
      {active.slice(0, MAX_SHOWN).map((d) => (
        <DomainRow
          key={d.domain}
          app={d.service_name}
          domain={d.domain}
          enforced={isEnforced(d.enforcement, 'maintenance')}
          detail={fleet?.items.find((e) => e.domain === d.domain)}
          now={now}
          overdueSeconds={fleet?.attention_after_seconds ?? 0}
        />
      ))}
      {active.length > MAX_SHOWN ? (
        <p className="text-xs text-muted-foreground">
          {t('domainBanner.more', { count: active.length - MAX_SHOWN })}
        </p>
      ) : null}
    </div>
  )
}

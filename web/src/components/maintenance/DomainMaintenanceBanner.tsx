import { Link } from '@tanstack/react-router'
import { useEffect, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { WrenchGlassIcon } from '@thesvg/ui-react'
import { ShellNotice } from '@/components/shell/banners/ShellNotice'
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
import { topicPollMs } from '@/lib/pollTier'
import { formatDateTime } from '@/lib/formatDate'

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
    <ShellNotice
      kind="domainMaintenance"
      instance={domain}
      tone="warning"
      icon={<WrenchGlassIcon />}
      text={
        enforced
          ? t('domainBanner.title', { domain })
          : t('domainBanner.titleNotEnforced', { domain })
      }
      action={
        <Button
          size="sm"
          variant="outline"
          className="shrink-0"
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
      }
      details={
        <>
          <p className="line-clamp-4">{line}</p>
          <Button
            size="sm"
            variant="outline"
            render={<Link to="/apps/$name/domains" params={{ name: app }} />}
          >
            {t('domainBanner.manage')}
          </Button>
        </>
      }
    />
  )
}

// Sticky for as long as any domain is in maintenance mode: it cannot be
// dismissed, so an operator never leaves a site down by accident.
export function DomainMaintenanceBanner() {
  const { data } = useQuery({
    ...domainsQueryOptions(),
    refetchInterval: () => topicPollMs('idle', 'domains'),
  })
  const active = (data ?? []).filter((d) => d.maintenance_enabled)
  // Details only decorate rows, so with no domain in maintenance the read is skipped.
  const { data: fleet } = useQuery({
    ...fleetMaintenanceQueryOptions(),
    enabled: active.length > 0,
  })
  const now = useNow()
  if (active.length === 0) return null
  return active.map((d) => (
    <DomainRow
      key={d.domain}
      app={d.service_name}
      domain={d.domain}
      enforced={isEnforced(d.enforcement, 'maintenance')}
      detail={fleet?.items.find((e) => e.domain === d.domain)}
      now={now}
      overdueSeconds={fleet?.attention_after_seconds ?? 0}
    />
  ))
}

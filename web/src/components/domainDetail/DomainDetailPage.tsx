import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ExternalLinkGlassIcon, RefreshCwGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button, buttonVariants } from '@/components/ui/button'
import { CloudflareBadge } from '../cloudflareSource/CloudflareBadge'
import { ZoneFavicon } from '../cloudflareHub/zonePicker/ZoneFavicon'
import { DomainAttachButton } from '../domainAttach/DomainAttachActions'
import {
  healthItems,
  overallState,
  present,
} from '../../lib/domainDetailChecks'
import {
  DomainNotFoundError,
  domainDetailKeys,
  domainDetailQueryOptions,
} from '../../queries/domainDetail'
import { useStartSync } from '../../queries/cloudflareInventory'
import { HealthRow, StateDot } from './HealthRow'
import {
  ActivitySection,
  CertSection,
  ConnectSection,
  DnsSection,
  RoutingSection,
  SecuritySection,
  TrafficSection,
} from './DomainSections'

function Quiet({ children }: Readonly<{ children: string }>) {
  return (
    <p role="status" className="py-8 text-center text-sm text-muted-foreground">
      {children}
    </p>
  )
}

export default function DomainDetailPage({
  hostname,
}: Readonly<{ hostname: string }>) {
  const { t } = useTranslation('domainDetail')
  const qc = useQueryClient()
  const { data, error, isPending } = useQuery(
    domainDetailQueryOptions(hostname),
  )
  const sync = useStartSync()

  if (error instanceof DomainNotFoundError && !error.pending) {
    return (
      <div className="space-y-2 py-8 text-center">
        <p className="text-sm font-medium">
          {t('notFound.title', { hostname })}
        </p>
        <Link to="/domains" className="text-sm text-muted-foreground underline">
          {t('notFound.back')}
        </Link>
      </div>
    )
  }
  if (error && !(error instanceof DomainNotFoundError)) {
    return <Quiet>{t('loadFailed')}</Quiet>
  }
  if (isPending || !data) return <Quiet>{t('loading')}</Quiet>

  const d = data
  const cf = present(d.cloudflare) ? d.cloudflare : null
  const items = healthItems(d)
  const overall = overallState(items)
  const hasCf = d.source !== 'levelrail' || cf !== null

  return (
    <div className="space-y-4">
      <header className="flex flex-wrap items-center gap-x-4 gap-y-2">
        <div className="flex min-w-0 items-center gap-2">
          <ZoneFavicon
            zoneId={cf?.zone_id ?? ''}
            name={d.hostname}
            favicon={cf?.favicon}
            className="size-6"
          />
          <h1 className="min-w-0 truncate text-lg font-semibold">
            {d.hostname}
          </h1>
        </div>
        <div className="flex flex-wrap items-center gap-1.5">
          {d.source !== 'cloudflare' ? (
            <Badge variant="muted">{t('source.levelrail')}</Badge>
          ) : null}
          <CloudflareBadge
            row={
              d.source === 'levelrail'
                ? {}
                : { source: 'cloudflare', zone_id: cf?.zone_id }
            }
          />
          <span className="inline-flex items-center gap-1.5 text-sm">
            <StateDot state={overall} />
            {t(`overall.${overall}`)}
          </span>
          {d.meta.pending ? (
            <Badge variant="info">{t('pendingChip')}</Badge>
          ) : null}
        </div>
        <div className="ml-auto flex flex-wrap items-center gap-2">
          <a
            href={d.app?.url || `https://${d.hostname}`}
            target="_blank"
            rel="noreferrer"
            className={buttonVariants({ variant: 'outline', size: 'sm' })}
          >
            {t('actions.open')}
            <ExternalLinkGlassIcon size="1.2em" />
          </a>
          {d.app ? null : <DomainAttachButton label={t('actions.attach')} />}
          {hasCf ? (
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={sync.isPending}
              onClick={() =>
                sync.mutate(undefined, {
                  onSuccess: () => {
                    void qc.invalidateQueries({
                      queryKey: domainDetailKeys.one(hostname),
                    })
                  },
                })
              }
            >
              <RefreshCwGlassIcon size="1.2em" />
              {t('actions.sync')}
            </Button>
          ) : null}
          {cf ? (
            <Link
              to="/hubs/cloudflare"
              search={{ tab: 'zones', zone: cf.zone_id }}
              className={buttonVariants({ variant: 'ghost', size: 'sm' })}
            >
              {t('actions.hub')}
            </Link>
          ) : null}
        </div>
      </header>

      <HealthRow items={items} detail={d} />

      <div className="grid gap-4 md:grid-cols-2">
        <RoutingSection d={d} />
        {present(d.dns) ? <DnsSection d={d} /> : null}
        {present(d.certificate) ? <CertSection d={d} /> : null}
        {present(d.security) ? <SecuritySection d={d} /> : null}
        {present(d.analytics) ? <TrafficSection d={d} /> : null}
        <ActivitySection d={d} />
        {d.cloudflare === null && d.source === 'levelrail' ? (
          <ConnectSection />
        ) : null}
      </div>
    </div>
  )
}

// ref: ebc97b9239e7

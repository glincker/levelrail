import { lazy, Suspense, useCallback, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useNavigate, useSearch } from '@tanstack/react-router'
import { useQuery, useSuspenseQuery } from '@tanstack/react-query'
import { PlusGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ZonesBanner } from './ZonesBanner'
import { dnsZonesQueryOptions } from '../../queries/dns'
import { domainsQueryOptions } from '../../queries/domains'
import type { DnsZone } from '../../types/dns'
import { DelegationWizard } from './DelegationWizard'
import { VirtualRows } from './VirtualRows'
import { LazyCloudflareBadge } from '../cloudflareSource/lazy'
import { ConnectNudge } from '../cloudflareSource/ConnectNudge'
import { LazySourceFilterBar } from '../cloudflareSource/lazy'
import {
  usePendingRefetch,
  useSourceFilter,
} from '../../hooks/useCloudflareSource'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { ListFilterInput } from '../ListFilterInput'
import { LazyDestroyedRecords } from '../dnsLeftovers/lazy'

// Loaded only when there is nothing to list, so the zones chunk stays small.
const DnsEmptyState = lazy(() => import('./DnsEmptyState'))

const GRID =
  'grid grid-cols-[minmax(0,2fr)_minmax(0,1fr)_minmax(0,1fr)_minmax(0,3fr)] items-center gap-3 px-4'

function ZoneRow({ zone }: { zone: DnsZone }) {
  const { t } = useTranslation('dns')
  return (
    <div
      className={`${GRID} h-12 border-b border-border text-sm last:border-b-0`}
    >
      <span className="flex min-w-0 flex-wrap items-center gap-2">
        <Link
          to="/dns/$zone"
          params={{ zone: zone.name }}
          className="truncate font-mono font-medium text-foreground hover:underline"
        >
          {zone.name}
        </Link>
        <LazyCloudflareBadge row={zone} withHubLink />
      </span>
      <span className="flex gap-1">
        <Badge variant={zone.status === 'active' ? 'success' : 'muted'}>
          {zone.status ?? t('zones.unknown')}
        </Badge>
        {zone.private ? (
          <Badge variant="outline">{t('zones.private')}</Badge>
        ) : null}
      </span>
      <span className="text-muted-foreground">
        {zone.record_count ?? t('zones.notReported')}
      </span>
      <TruncatedText
        as="span"
        text={zone.name_servers.join(', ')}
        className="truncate font-mono text-xs text-muted-foreground"
      />
    </div>
  )
}

/** ZonesPage lists every zone the connected provider can see, with the onboarding wizard. */
export function ZonesPage() {
  const { t } = useTranslation('dns')
  const urlSource = useSearch({ from: '/dns/' }).source
  const navigate = useNavigate({ from: '/dns/' })
  const {
    connected: cfConnected,
    source,
    setSource,
  } = useSourceFilter(urlSource, (next) => {
    void navigate({
      search: next === 'all' ? {} : { source: next },
      replace: true,
    })
  })
  const { data, refetch } = useSuspenseQuery(dnsZonesQueryOptions(source))
  const pending = usePendingRefetch(data.meta?.cloudflare, refetch)
  const [wizard, setWizard] = useState(false)
  const connected = data.provider !== 'none'
  const [filter, setFilter] = useState('')
  const needle = filter.trim().toLowerCase()
  const shown = needle
    ? data.zones.filter((z) =>
        [z.name, ...z.name_servers].some((v) =>
          v.toLowerCase().includes(needle),
        ),
      )
    : data.zones

  const empty = !connected || data.zones.length === 0
  const domains = useQuery({ ...domainsQueryOptions(), enabled: empty })
  const named = (domains.data ?? []).filter((d) => !d.automatic)
  const emptyKind = connected
    ? 'noZones'
    : domains.isSuccess && named.length === 0
      ? 'noDomains'
      : 'noProvider'
  const refetchZones = useCallback(
    async () => (await refetch()).data?.zones,
    [refetch],
  )
  const addZone = (
    <Button size="sm" onClick={() => setWizard(true)}>
      <PlusGlassIcon size="1.4em" />
      {t('page.addZone')}
    </Button>
  )

  return (
    <div className="mx-auto flex w-full min-w-0 max-w-(--glinr-content-max) flex-col gap-(--glinr-page-gap)">
      {/* Compact always: the empty panel below carries its own art and next step. */}
      <ZonesBanner
        empty={false}
        helpLabel={t('page.help')}
        action={
          connected ? (
            <>
              <Badge variant="outline">
                {t('page.provider', { provider: data.provider })}
              </Badge>
              {addZone}
            </>
          ) : null
        }
      />
      <ConnectNudge />
      <LazySourceFilterBar
        connected={cfConnected}
        source={source}
        onChange={setSource}
        pending={pending}
        stale={data.meta?.cloudflare?.stale === true}
      />
      {empty ? (
        <Suspense fallback={null}>
          <DnsEmptyState
            kind={emptyKind}
            zones={data.zones}
            firstDomain={named[0]?.domain ?? ''}
            refetchZones={refetchZones}
          />
        </Suspense>
      ) : (
        <>
          <ListFilterInput
            value={filter}
            onChange={setFilter}
            matched={shown.length}
          />
          {shown.length > 0 ? (
            <VirtualRows
              items={shown}
              rowHeight={48}
              getKey={(z) => z.id}
              renderRow={(z) => <ZoneRow zone={z} />}
              header={
                <div
                  className={`${GRID} sticky top-0 z-10 border-b border-border bg-card py-2 text-xs font-medium text-muted-foreground`}
                >
                  <span>{t('zones.col.name')}</span>
                  <span>{t('zones.col.status')}</span>
                  <span>{t('zones.col.records')}</span>
                  <span>{t('zones.col.nameServers')}</span>
                </div>
              }
            />
          ) : null}
        </>
      )}
      {empty ? null : (
        <LazyDestroyedRecords zones={data.zones.map((z) => z.name)} />
      )}
      {wizard ? <DelegationWizard open onOpenChange={setWizard} /> : null}
    </div>
  )
}

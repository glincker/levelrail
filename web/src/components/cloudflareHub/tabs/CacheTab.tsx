import { Suspense, lazy, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { GlobeGlassIcon, TrashGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { NativeSelect } from '@/components/ui/native-select'
import { Switch } from '@/components/ui/switch'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import { toast } from '@/components/ui/toast'
import { formatDateTime, formatNumber } from '../../../lib/formatDate'
import { formatSize } from '../../../lib/format'
import {
  isCacheUnavailable,
  isMissingGrant,
  useDevMode,
  useZoneAnalytics,
  useZoneCache,
  type AnalyticsRange,
  type ZoneCache,
} from '../../../queries/cloudflareCache'
import { useCloudflareCan } from '../../../queries/cloudflareGrants'
import { useCloudflareZones } from '../../../queries/cloudflareZones'
import { cacheErrorMessage, hitRatio, minutesLeft } from '../cache/cacheModel'
import { PurgeSheet } from '../cache/PurgeSheet'
import { chipClass } from '../r2/r2Model'
import type { CloudflareTabProps } from '../tabRegistry'

const AnalyticsChart = lazy(() => import('../cache/AnalyticsChart'))
const RANGES: readonly AnalyticsRange[] = ['24h', '7d', '30d']
const WRITE = 'cloudflare.edge.write'
const TICK_MS = 30_000

function useNow() {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    const id = window.setInterval(() => setNow(Date.now()), TICK_MS)
    return () => window.clearInterval(id)
  }, [])
  return now
}

function Chip({ label, value }: Readonly<{ label: string; value: string }>) {
  return (
    <li className="flex items-center gap-1.5 rounded-md bg-muted/60 px-2 py-1 text-xs">
      <span className="text-muted-foreground">{label}</span>
      <span className="font-medium">{value}</span>
    </li>
  )
}

function Quiet({ children }: Readonly<{ children: string }>) {
  return (
    <p role="status" className="text-sm text-muted-foreground">
      {children}
    </p>
  )
}

function Settings({
  cache,
  canWrite,
  reason,
  zoneId,
}: Readonly<{
  cache: ZoneCache
  canWrite: boolean
  reason: string
  zoneId: string
}>) {
  const { t } = useTranslation('cloudflareHub')
  const now = useNow()
  const dev = useDevMode(zoneId)
  const [error, setError] = useState('')
  const on = cache.development_mode.on
  const left = minutesLeft(cache.development_mode.expires_at, now)
  const state = (v: string) =>
    v === 'on' || v === 'off' ? t(`cache.state.${v}`) : v
  const ttl =
    cache.browser_ttl === 0
      ? t('cache.ttlRespect')
      : t('cache.ttlSeconds', { value: formatNumber(cache.browser_ttl) })
  return (
    <div className="grid gap-3">
      <ul aria-label={t('cache.settings')} className="flex flex-wrap gap-1.5">
        <Chip label={t('cache.cacheLevel')} value={cache.cache_level} />
        <Chip label={t('cache.browserTtl')} value={ttl} />
        <Chip
          label={t('cache.alwaysOnline')}
          value={state(cache.always_online)}
        />
        <Chip label={t('cache.tiered')} value={state(cache.tiered_cache)} />
      </ul>
      <div className="flex flex-wrap items-center gap-3 text-sm">
        <Switch
          aria-label={t('cache.devMode')}
          checked={on}
          disabled={!canWrite || dev.isPending}
          onCheckedChange={(next) => {
            setError('')
            dev.mutate(next, {
              onSuccess: () =>
                toast.add({
                  type: 'success',
                  title: t(next ? 'cache.devOn' : 'cache.devOff'),
                }),
              onError: (e) => setError(cacheErrorMessage(e, t)),
            })
          }}
        />
        <span>{t('cache.devMode')}</span>
        {on ? (
          <Badge variant="warning" aria-live="polite">
            {left > 0
              ? t('cache.devLeft', { minutes: left })
              : t('cache.devEnding')}
          </Badge>
        ) : null}
        {canWrite ? null : (
          <span className="text-xs text-muted-foreground">{reason}</span>
        )}
      </div>
      {error ? (
        <p role="alert" className="text-sm text-destructive">
          {error}
        </p>
      ) : null}
    </div>
  )
}

function Purges({ cache }: Readonly<{ cache: ZoneCache }>) {
  const { t } = useTranslation('cloudflareHub')
  if (cache.recent_purges.length === 0)
    return (
      <p className="text-sm text-muted-foreground">{t('cache.noPurges')}</p>
    )
  return (
    <ul aria-label={t('cache.recent')} className="grid gap-1.5">
      {cache.recent_purges.map((p) => (
        <li
          key={`${p.at}-${p.kind}-${p.by}`}
          className="flex flex-wrap items-center gap-x-3 gap-y-1 rounded-lg bg-muted/40 px-3 py-2 text-xs"
        >
          <time dateTime={p.at}>
            {formatDateTime(p.at, { dateStyle: 'medium', timeStyle: 'short' })}
          </time>
          {p.by ? <span className="text-muted-foreground">{p.by}</span> : null}
          <Badge variant="default">{t(`cache.kind.${p.kind}`)}</Badge>
          <span>{t('cache.purgeCount', { count: p.count })}</span>
          <Badge variant="muted">{t(`cache.source.${p.source}`)}</Badge>
        </li>
      ))}
    </ul>
  )
}

function Analytics({ zoneId }: Readonly<{ zoneId: string }>) {
  const { t } = useTranslation('cloudflareHub')
  const [picked, setPicked] = useState<AnalyticsRange | null>(null)
  const day = useZoneAnalytics(zoneId, '24h')
  // An empty last day is not useful, so the first view falls back to a week.
  const range: AnalyticsRange =
    picked ?? (day.data && day.data.series.length === 0 ? '7d' : '24h')
  const q = useZoneAnalytics(zoneId, range)
  const data = q.data
  const ratio = data ? hitRatio(data.totals) : null
  return (
    <section aria-label={t('cache.analytics')} className="grid gap-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 className="text-sm font-semibold">{t('cache.analytics')}</h2>
        <ul aria-label={t('cache.rangeLabel')} className="flex gap-1.5">
          {RANGES.map((r) => (
            <li key={r}>
              <button
                type="button"
                aria-pressed={range === r}
                className={chipClass(range === r)}
                onClick={() => setPicked(r)}
              >
                {t(`cache.range.${r}`)}
              </button>
            </li>
          ))}
        </ul>
      </div>
      {q.isPending ? <TableSkeleton columnCount={3} /> : null}
      {q.isError ? (
        <div role="alert" className="flex flex-wrap items-center gap-3 text-sm">
          <span>
            {isMissingGrant(q.error)
              ? t('cache.noAccess')
              : t('cache.analyticsError')}
          </span>
          {isMissingGrant(q.error) ? null : (
            <Button
              type="button"
              size="sm"
              variant="outline"
              onClick={() => void q.refetch()}
            >
              {t('cache.retry')}
            </Button>
          )}
        </div>
      ) : null}
      {data ? (
        <>
          <p className="text-xs text-muted-foreground">
            {t('cache.rangeShown', {
              since: formatDateTime(data.range.since, {
                dateStyle: 'medium',
                timeStyle: 'short',
              }),
              until: formatDateTime(data.range.until, {
                dateStyle: 'medium',
                timeStyle: 'short',
              }),
            })}
          </p>
          <ul aria-label={t('cache.totals')} className="flex flex-wrap gap-1.5">
            <li>
              <Badge variant="success">
                {t('cache.hitRatio', {
                  value:
                    ratio === null
                      ? t('cache.none')
                      : formatNumber(ratio, {
                          style: 'percent',
                          maximumFractionDigits: 1,
                        }),
                })}
              </Badge>
            </li>
            <Chip
              label={t('cache.requests')}
              value={formatNumber(data.totals.requests)}
            />
            <Chip
              label={t('cache.bytes')}
              value={`${formatSize(data.totals.cached_bytes)} / ${formatSize(data.totals.bytes)}`}
            />
            <Chip
              label={t('cache.status4xx')}
              value={formatNumber(data.totals.status_4xx)}
            />
            <Chip
              label={t('cache.status5xx')}
              value={formatNumber(data.totals.status_5xx)}
            />
          </ul>
          {data.series.length === 0 ? (
            <p className="text-sm text-muted-foreground">
              {t('cache.noAnalytics')}
            </p>
          ) : (
            <Suspense fallback={<TableSkeleton columnCount={3} />}>
              <AnalyticsChart
                series={data.series}
                step={data.range.step}
                range={data.range}
              />
            </Suspense>
          )}
        </>
      ) : null}
    </section>
  )
}

export default function CacheTab({ canWrite, focus }: CloudflareTabProps) {
  const { t } = useTranslation('cloudflareHub')
  const zones = useCloudflareZones(true)
  const [picked, setPicked] = useState('')
  const [purging, setPurging] = useState(false)
  const list = zones.data?.zones ?? []
  const zone = list.find((z) => z.id === (picked || focus?.zone)) ?? list[0]
  const zoneId = zone?.id ?? ''
  const cache = useZoneCache(zoneId)
  const hasGrant = useCloudflareCan(WRITE, `zone:${zoneId}`)
  const writable = canWrite && hasGrant
  const reason = canWrite ? t('cache.needsGrant') : t('cache.readOnly')
  if (zones.isPending) return <TableSkeleton columnCount={3} />
  if (zones.isError)
    return isCacheUnavailable(zones.error) ? (
      <Quiet>{t('cache.unavailableBody')}</Quiet>
    ) : (
      <div role="alert" className="flex flex-wrap items-center gap-3 text-sm">
        <span>{t('cache.loadError')}</span>
        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={() => void zones.refetch()}
        >
          {t('cache.retry')}
        </Button>
      </div>
    )
  if (!zone)
    return (
      <EmptyState
        icon={<GlobeGlassIcon className="size-6" />}
        title={t('cache.noZones')}
        description={t('cache.noZonesBody')}
      />
    )
  return (
    <div className="grid gap-4">
      <div className="flex flex-wrap items-center gap-2">
        <label htmlFor="cf-cache-zone" className="text-sm font-medium">
          {t('cache.zone')}
        </label>
        <NativeSelect
          id="cf-cache-zone"
          value={zone.id}
          onChange={(e) => setPicked(e.target.value)}
        >
          {list.map((z) => (
            <option key={z.id} value={z.id}>
              {z.name}
            </option>
          ))}
        </NativeSelect>
        <Button
          type="button"
          size="sm"
          variant="outline"
          className="ml-auto"
          disabled={!writable}
          title={writable ? undefined : reason}
          onClick={() => setPurging(true)}
        >
          <TrashGlassIcon />
          {t('cache.purge')}
        </Button>
      </div>
      {cache.isPending ? <TableSkeleton columnCount={3} /> : null}
      {cache.isError ? (
        isCacheUnavailable(cache.error) ? (
          <Quiet>{t('cache.unavailableBody')}</Quiet>
        ) : isMissingGrant(cache.error) ? (
          <Quiet>{t('cache.noAccess')}</Quiet>
        ) : (
          <div
            role="alert"
            className="flex flex-wrap items-center gap-3 text-sm"
          >
            <span>{t('cache.loadError')}</span>
            <Button
              type="button"
              size="sm"
              variant="outline"
              onClick={() => void cache.refetch()}
            >
              {t('cache.retry')}
            </Button>
          </div>
        )
      ) : null}
      {cache.data ? (
        <>
          <Settings
            cache={cache.data}
            canWrite={writable}
            reason={reason}
            zoneId={zone.id}
          />
          <section aria-label={t('cache.recent')} className="grid gap-2">
            <h2 className="text-sm font-semibold">{t('cache.recent')}</h2>
            <Purges cache={cache.data} />
          </section>
        </>
      ) : null}
      {cache.isError &&
      (isCacheUnavailable(cache.error) ||
        isMissingGrant(cache.error)) ? null : (
        <Analytics zoneId={zone.id} />
      )}
      {purging ? (
        <PurgeSheet
          zoneId={zone.id}
          zoneName={zone.name}
          onClose={() => setPurging(false)}
        />
      ) : null}
    </div>
  )
}

// ref: 751f22abc02d

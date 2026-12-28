import { useMemo } from 'react'
import { useNavigate } from '@tanstack/react-router'
import { useQuery, type UseQueryResult } from '@tanstack/react-query'
import {
  ActivityGlassIcon,
  CpuGlassIcon,
  PackageGlassIcon,
  RocketGlassIcon,
  ServerGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { MetricTile } from '@/components/kit'
import type { AppListEntry } from '../../types/appDetail'
import type { AppsSummary } from '../../queries/appPages'
import { useTranslation } from 'react-i18next'
import { ERROR_RATE_MIN_REQUESTS, errorTone } from '../../lib/fleetThresholds'
import {
  deploysPerHour,
  errorReading,
  flattenAttempts,
  nodeCounts,
  pickSampleApps,
  summarizeTraffic,
} from '../../lib/fleetStats'
import { ApiError } from '../../lib/apiError'
import { LoadError } from '../LoadError'
import { useMinuteNow } from '../../hooks/useMinuteNow'
import { nodeListQueryOptions } from '../../queries/nodes'
import { useGpuNodes } from '../../queries/models'
import { useFleetDeploys } from '../../queries/fleetTraffic'
import { useAppsMetrics } from '../../queries/appsMetrics'
import { InstanceWideLabel } from './ScopeIndicator'
import { pollMs } from '@/lib/pollTier'

export const SAMPLE_APP_CAP = 8

export function FleetTiles({
  summary,
  sample,
}: {
  summary: AppsSummary
  sample: AppListEntry[]
}) {
  'use memo'
  const navigate = useNavigate()
  const { t: tr } = useTranslation('dashboard')
  const now = useMinuteNow()
  const names = useMemo(() => pickSampleApps(sample, SAMPLE_APP_CAP), [sample])
  const traffic = useAppsMetrics()
  const deploys = useFleetDeploys(names)
  const nodes = useQuery({
    ...nodeListQueryOptions(),
    retry: false,
    // Node heartbeat never publishes, so this keeps the normal pace.
    refetchInterval: pollMs('steady'),
  })
  const gpus = useGpuNodes()

  const buckets = summary
  const t = summarizeTraffic(traffic.data ?? [])
  const d = deploysPerHour(flattenAttempts(deploys.byApp), now)
  const nodeTotals = nodeCounts(nodes.data ?? [])
  const errors = errorReading(t, ERROR_RATE_MIN_REQUESTS)
  const gpuCount = (gpus.data ?? []).reduce(
    (sum, g) => sum + (g.present ? g.gpu_count : 0),
    0,
  )
  const sampled = tr('tiles.lastHour')
  // 501 means the feature is off, which is a real "nothing", not a failure.
  const queries: UseQueryResult<unknown, Error>[] = [traffic, nodes, gpus]
  const failed = queries.filter(
    (q) =>
      q.error &&
      !q.data &&
      !(q.error instanceof ApiError && q.error.status === 501),
  )
  const trafficFailed = failed.includes(traffic)
  const nodesFailed = failed.includes(nodes)
  const unknown = tr('fleet.reserved.unknown')

  return (
    <div className="@container">
      <div className="grid grid-cols-2 gap-3 @2xl:grid-cols-3 @5xl:grid-cols-5">
        <MetricTile
          label={tr('tiles.appsRunning')}
          icon={<PackageGlassIcon className="size-5" />}
          value={`${buckets.running} / ${summary.total}`}
          tone={buckets.failing > 0 ? 'danger' : 'success'}
          onClick={() => void navigate({ to: '/apps' })}
        />
        <MetricTile
          label={tr('tiles.requests')}
          icon={<ActivityGlassIcon className="size-5" />}
          value={
            trafficFailed
              ? unknown
              : t.ratePerSec > 0
                ? Number(t.ratePerSec.toFixed(1))
                : tr('tiles.idle')
          }
          unit={t.ratePerSec > 0 ? 'req/s' : undefined}
          series={t.ratePerSec > 0 ? t.series : undefined}
          cta={
            trafficFailed || t.ratePerSec > 0
              ? undefined
              : {
                  label: tr('tiles.addDomain'),
                  onAction: () => void navigate({ to: '/domains' }),
                }
          }
          tone={trafficFailed ? 'neutral' : 'accent'}
          info={sampled}
          loading={traffic.isPending}
        />
        <MetricTile
          label={tr('tiles.errorRate')}
          icon={<TriangleAlertGlassIcon className="size-5 text-tone-warning" />}
          value={
            trafficFailed
              ? unknown
              : errors.kind === 'value'
                ? Number(errors.pct.toFixed(2))
                : tr('tiles.noTraffic')
          }
          unit={errors.kind === 'value' ? '%' : undefined}
          tone={errors.kind === 'value' ? errorTone(errors.pct) : 'neutral'}
          loading={traffic.isPending}
        />
        <MetricTile
          label={tr('tiles.deploys24h')}
          icon={<RocketGlassIcon className="size-5" />}
          value={d.total}
          series={d.total > 0 ? d.buckets : undefined}
          tone="info"
          cta={
            d.total > 0
              ? undefined
              : {
                  label: tr('tiles.deployApp'),
                  onAction: () => void navigate({ to: '/apps' }),
                }
          }
          loading={deploys.isPending}
        />
        <MetricTile
          label={tr('tiles.nodesOnline')}
          icon={<ServerGlassIcon className="size-5" />}
          value={
            nodesFailed ? unknown : `${nodeTotals.online} / ${nodeTotals.total}`
          }
          tone={
            nodesFailed
              ? 'neutral'
              : nodeTotals.online < nodeTotals.total
                ? 'warning'
                : 'success'
          }
          loading={nodes.isPending}
          note={<InstanceWideLabel />}
          onClick={() => void navigate({ to: '/nodes' })}
        />
        {gpuCount > 0 || failed.includes(gpus) ? (
          <MetricTile
            label={tr('tiles.gpus')}
            icon={<CpuGlassIcon className="size-5" />}
            value={failed.includes(gpus) ? unknown : gpuCount}
            tone={failed.includes(gpus) ? 'neutral' : 'accent'}
          />
        ) : null}
      </div>
      {failed.length > 0 ? (
        <div className="mt-3">
          <LoadError
            title={tr('widgets.fleet')}
            error={failed[0]?.error}
            onRetry={() => failed.forEach((q) => void q.refetch())}
          />
        </div>
      ) : null}
    </div>
  )
}

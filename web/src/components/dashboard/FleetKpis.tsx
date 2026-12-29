import { useMemo, type ReactNode } from 'react'
import { useNavigate } from '@tanstack/react-router'
import { useQuery, type UseQueryResult } from '@tanstack/react-query'
import {
  ActivityGlassIcon,
  CpuGlassIcon,
  RocketGlassIcon,
  ServerGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import { Sparkline } from '@/components/kit'
import { TONE, type Tone } from '@/components/kit/tone'
import { CARD_SURFACE, CARD_SURFACE_INTERACTIVE } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { cn } from '@/lib/utils'
import { pollMs } from '@/lib/pollTier'
import type { AppListEntry } from '../../types/appDetail'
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
import { SAMPLE_APP_CAP } from './FleetTiles'

interface KpiProps {
  label: string
  icon: ReactNode
  value: string | number
  unit?: string
  tone: Tone
  series?: number[]
  loading?: boolean
  // Whole tile acts as one button, so a tile with no data can still point at the fix.
  action?: { label?: string; run: () => void }
}

function Kpi({
  label,
  icon,
  value,
  unit,
  tone,
  series,
  loading,
  action,
}: KpiProps) {
  'use memo'
  if (loading) return <Skeleton className="h-12 w-full rounded-lg" />
  const body = (
    <>
      <span className="flex items-center gap-1.5 text-xs leading-tight text-muted-foreground">
        <span className="shrink-0 [&_svg]:size-5">{icon}</span>
        <span className="min-w-0 break-words">{label}</span>
      </span>
      <span className="flex min-w-0 items-center gap-2">
        <span
          className={cn(
            'min-w-0 text-lg leading-tight font-semibold tabular-nums',
            TONE[tone].text,
          )}
        >
          {value}
          {unit ? (
            <span className="ml-0.5 text-xs font-normal text-muted-foreground">
              {unit}
            </span>
          ) : null}
        </span>
        {action?.label ? (
          <span className="ml-auto text-right text-xs leading-tight font-medium text-primary">
            {action.label}
          </span>
        ) : series ? (
          <span className="ml-auto max-sm:hidden">
            <Sparkline
              values={series}
              tone={tone}
              width={56}
              height={22}
              ariaLabel={`${label} trend`}
            />
          </span>
        ) : null}
      </span>
    </>
  )
  const frame = cn(
    CARD_SURFACE,
    'flex min-h-12 w-full flex-col justify-center gap-1 px-3 py-2 text-left',
  )
  return action ? (
    <button
      type="button"
      onClick={action.run}
      className={cn(
        frame,
        CARD_SURFACE_INTERACTIVE,
        'focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none',
      )}
    >
      {body}
    </button>
  ) : (
    <div className={frame}>{body}</div>
  )
}

/** FleetKpis is the one-row KPI strip: label and number share a line, trends come from data already queried. */
export function FleetKpis({ sample }: { sample: AppListEntry[] }) {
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
    refetchInterval: pollMs('steady'),
  })
  const gpus = useGpuNodes()

  const t = summarizeTraffic(traffic.data ?? [])
  const d = deploysPerHour(flattenAttempts(deploys.byApp), now)
  const nodeTotals = nodeCounts(nodes.data ?? [])
  const errors = errorReading(t, ERROR_RATE_MIN_REQUESTS)
  const gpuCount = (gpus.data ?? []).reduce(
    (sum, g) => sum + (g.present ? g.gpu_count : 0),
    0,
  )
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
  const go = (to: '/apps' | '/domains' | '/nodes') => () =>
    void navigate({ to })

  return (
    <div className="@container">
      <div
        role="group"
        aria-label={tr('widgets.fleet')}
        className="grid grid-cols-2 gap-2 @3xl:grid-cols-4 [&>:last-child:nth-child(odd)]:col-span-2 @3xl:[&>:last-child:nth-child(odd)]:col-span-1"
      >
        <Kpi
          label={tr('tiles.requests')}
          icon={<ActivityGlassIcon />}
          value={
            trafficFailed
              ? unknown
              : t.ratePerSec > 0
                ? Number(t.ratePerSec.toFixed(1))
                : tr('tiles.idle')
          }
          unit={t.ratePerSec > 0 ? 'req/s' : undefined}
          series={t.ratePerSec > 0 ? t.series : undefined}
          tone={trafficFailed ? 'neutral' : 'accent'}
          loading={traffic.isPending}
          action={
            trafficFailed || t.ratePerSec > 0
              ? undefined
              : { label: tr('tiles.addDomain'), run: go('/domains') }
          }
        />
        <Kpi
          label={tr('tiles.errorRate')}
          icon={<TriangleAlertGlassIcon />}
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
        <Kpi
          label={tr('tiles.deploys24h')}
          icon={<RocketGlassIcon />}
          value={d.total}
          series={d.total > 0 ? d.buckets : undefined}
          tone="info"
          loading={deploys.isPending}
          action={
            d.total > 0
              ? undefined
              : { label: tr('tiles.deployApp'), run: go('/apps') }
          }
        />
        <Kpi
          label={tr('tiles.nodesOnline')}
          icon={<ServerGlassIcon />}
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
          action={{ run: go('/nodes') }}
        />
        {gpuCount > 0 || failed.includes(gpus) ? (
          <Kpi
            label={tr('tiles.gpus')}
            icon={<CpuGlassIcon />}
            value={failed.includes(gpus) ? unknown : gpuCount}
            tone={failed.includes(gpus) ? 'neutral' : 'accent'}
          />
        ) : null}
      </div>
      {failed.length > 0 ? (
        <div className="mt-2">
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

// ref: cb6eaa8a2b75

import { useMemo, type ReactNode } from 'react'
import { useNavigate } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import { Skeleton } from '@/components/ui/skeleton'
import { LazyMetricChartCard as MetricChartCard } from '@/components/LazyMetricChartCard'
import { ExternalLinkGlassIcon } from '@thesvg/ui-react'
import { isDashboardMetric, isHttpUrl } from '@/lib/dashboardGrid'
import { chartPalette } from '@/lib/chartPalette'
import { changeMarkers } from '@/lib/changeMarkers'
import { formatMoney } from '@/lib/usageFormat'
import { mergeMetricSeries, type ChartUnit } from '@/lib/metricChart'
import type { ResolvedTimeRange } from '@/lib/timeRange'
import { getProjectScope } from '@/lib/projectScope'
import { useEnvironmentScope } from '@/lib/environmentScope'
import { useAlertRules } from '@/queries/alerts'
import { useAppChanges } from '@/queries/appChanges'
import { appsSummaryQueryOptions } from '@/queries/appPages'
import { fetchTimeline } from '@/queries/appTimeline'
import { useAppTraffic } from '@/queries/appTraffic'
import { useDatabaseMetricSeries } from '@/queries/databaseMetrics'
import { useDatabases } from '@/queries/databases'
import { InstanceWideLabel } from '@/components/dashboard/ScopeIndicator'
import { useLogSearch } from '@/queries/logs'
import { useMetricSeries } from '@/queries/metrics'
import { useNodeMetricSeries } from '@/queries/nodeMetrics'
import { useNodeCapacityForecast, useNodeListOptional } from '@/queries/nodes'
import { useResourceList } from '@/queries/resources'
import { useUsageReport } from '@/queries/usage'
import { AttentionWidget } from './widgets/AttentionWidget'
import { DeployActivityWidget } from './widgets/DeployActivityWidget'
import { FleetCapacityWidget } from './widgets/FleetCapacityWidget'
import { FleetHealthWidget } from './widgets/FleetHealthWidget'
import { FleetMapWidget } from './widgets/FleetMapWidget'
import { FleetTrafficWidget } from './widgets/FleetTrafficWidget'
import {
  AppsOnClustersWidget,
  ClusterHealthWidget,
  ClusterNodesWidget,
  ClusterWorkloadsWidget,
  RolloutActivityWidget,
} from './widgets/ClusterWidgets'
import {
  BackupsSummaryWidget,
  CloudSummaryWidget,
  CloudResourcesWidget,
  SecurityFindingsWidget,
  CertsExpiringWidget,
  BackupRunsWidget,
  SecuritySummaryWidget,
  SloSummaryWidget,
} from './widgets/FleetSummaryWidgets'
import { QuietAppsWidget } from './widgets/QuietAppsWidget'
import { TopAppsWidget } from './widgets/TopAppsWidget'
import { UpNextWidget } from './widgets/UpNextWidget'
import type { DashboardWidget } from '@/types/dashboards'
import { QueryWidget } from './QueryWidget'
import type { MetricName } from '@/types/metrics'
import type { NodeMetricName } from '@/types/nodeMetrics'
import { formatDateTime, formatTime } from '@/lib/formatDate'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { ClipReveal } from '@/components/ui/ClipReveal'

const LOG_LINES = 50
const TIMELINE_ROWS = 8
const COST_ROWS = 5
const NO_FILTER = { q: '', kind: '', tags: [] } as const

function unitFor(metric: string): ChartUnit {
  if (metric.endsWith('cpu_percent')) return 'cpu'
  if (metric.endsWith('_percent')) return 'percent'
  if (metric.endsWith('_bytes')) return 'bytes'
  if (metric.endsWith('_seconds')) return 'seconds'
  return 'count'
}

function Muted({ children }: { children: string }) {
  return <p className="text-sm text-muted-foreground">{children}</p>
}

function Stat({
  value,
  label,
  note,
}: {
  value: string
  label: string
  note?: ReactNode
}) {
  return (
    <div>
      <p className="text-2xl font-semibold tabular-nums">{value}</p>
      <p className="text-sm text-muted-foreground">{label}</p>
      {note}
    </div>
  )
}

function MetricWidget({
  w,
  range,
  withChanges,
}: {
  w: DashboardWidget
  range: ResolvedTimeRange
  withChanges: boolean
}) {
  const { t } = useTranslation('dashboards')
  const kind = w.target?.kind
  const name = w.target?.name ?? ''
  const metric = w.metric ?? 'cpu_percent'
  const nodes = useNodeListOptional()
  const nodeId =
    nodes.data?.find((n) => n.name === name || n.id === name)?.id ?? name
  const params = { from: range.from, to: range.to, step: range.step }
  const app = useMetricSeries(name, metric as MetricName, params, {
    enabled: kind === 'app',
  })
  const db = useDatabaseMetricSeries(name, metric as MetricName, params, {
    enabled: kind === 'database',
  })
  const node = useNodeMetricSeries(nodeId, metric as NodeMetricName, params, {
    enabled: kind === 'node' && nodes.isFetched,
    retry: false,
  })
  const q = kind === 'node' ? node : kind === 'database' ? db : app
  const rows = useMemo(() => mergeMetricSeries(q.data, undefined), [q.data])
  const changes = useAppChanges(name, '', withChanges && kind === 'app')
  const navigate = useNavigate()
  const markers = useMemo(
    () =>
      changeMarkers(
        changes.data?.changes ?? [],
        range.from.getTime(),
        range.to.getTime(),
        (c, isDeploy, at) =>
          t(isDeploy ? 'markers.deploy' : 'markers.change', {
            title: c.title,
            time: formatDateTime(new Date(at)),
          }),
      ),
    [changes.data, range, t],
  )
  const label = isDashboardMetric(metric) ? t(`metric.${metric}`) : metric
  return (
    <MetricChartCard
      title={label}
      unit={unitFor(metric)}
      primaryLabel={label}
      primaryColor={chartPalette.primary}
      rows={rows}
      range={range}
      isLoading={q.isLoading}
      error={q.error}
      markers={markers}
      onMarkerClick={(m) => {
        if (m.kind === 'deploy') {
          void navigate({
            to: '/apps/$name/deploys/$deployId/logs',
            params: { name, deployId: m.key },
          })
        }
      }}
    />
  )
}

function TrafficWidget({
  app,
  field,
}: {
  app: string
  field: 'p95' | 'error'
}) {
  const { t } = useTranslation('dashboards')
  const q = useAppTraffic(app)
  if (q.isLoading) return <Skeleton className="h-12 w-24" />
  if (!q.data || !q.data.hasTraffic)
    return <Muted>{t('widget.noTraffic')}</Muted>
  const cur = q.data.current
  return field === 'p95' ? (
    <div className="flex gap-6">
      <Stat value={`${Math.round(cur.p95Ms)} ms`} label={t('widget.p95')} />
      <Stat value={cur.ratePerSec.toFixed(2)} label={t('widget.reqPerSec')} />
    </div>
  ) : (
    <Stat
      value={`${(cur.errorRate * 100).toFixed(2)}%`}
      label={t('widget.errorShare')}
    />
  )
}

function LogWidget({
  w,
  range,
}: {
  w: DashboardWidget
  range: ResolvedTimeRange
}) {
  const { t } = useTranslation('dashboards')
  const q = useLogSearch(w.target?.name ?? '', {
    from: range.from,
    to: range.to,
    q: w.query,
    limit: LOG_LINES,
  })
  if (q.isLoading) return <Skeleton className="h-24 w-full" />
  if (q.error) return <Muted>{q.error.message}</Muted>
  const lines = q.data?.entries ?? []
  if (lines.length === 0) return <Muted>{t('widget.noLogs')}</Muted>
  return (
    <ol
      className="max-h-64 overflow-auto rounded-sm font-mono text-xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/60"
      tabIndex={0}
    >
      {lines.map((l, i) => (
        <li
          key={`${l.timestamp}-${i}`}
          className="whitespace-pre-wrap break-all"
        >
          <span className="text-muted-foreground">
            {formatTime(new Date(l.timestamp))}{' '}
          </span>
          {l.message}
        </li>
      ))}
    </ol>
  )
}

function DeployWidget({ app }: { app: string }) {
  const { t } = useTranslation('dashboards')
  const q = useQuery({
    queryKey: ['custom-dashboards', 'timeline', app],
    queryFn: () => fetchTimeline(app),
    retry: false,
    enabled: app !== '',
  })
  if (q.isLoading) return <Skeleton className="h-24 w-full" />
  const rows = (q.data ?? []).slice(0, TIMELINE_ROWS)
  if (rows.length === 0) return <Muted>{t('widget.noDeploys')}</Muted>
  return (
    <ul className="space-y-1.5 text-sm">
      {rows.map((r) => (
        <li key={r.id} className="flex items-baseline justify-between gap-3">
          <TruncatedText as="span" text={r.title} className="truncate" />
          <span className="shrink-0 text-xs text-muted-foreground">
            {r.status} {formatDateTime(new Date(r.at))}
          </span>
        </li>
      ))}
    </ul>
  )
}

function CountsWidget() {
  const { t } = useTranslation('dashboards')
  const environment = useEnvironmentScope()
  const project = getProjectScope()
  const scoped = environment !== '' || project !== ''
  const q = useResourceList({ ...NO_FILTER, tags: [] })
  // Apps and databases honour the picker through the same filters their lists use; nodes and domains are instance-wide.
  const apps = useQuery({ ...appsSummaryQueryOptions(), enabled: scoped })
  const dbs = useDatabases(scoped)
  if (q.isLoading || (scoped && (apps.isLoading || dbs.isLoading))) {
    return <Skeleton className="h-12 w-full" />
  }
  const counts = { ...(q.data?.counts ?? {}) }
  if (scoped) {
    counts.app = apps.data?.total ?? 0
    counts.database = dbs.data?.length ?? 0
  }
  return (
    <div className="flex flex-wrap gap-6">
      {(['app', 'database', 'node', 'domain'] as const).map((k) => (
        <Stat
          key={k}
          value={String(counts[k] ?? 0)}
          label={t(`widget.count.${k}`)}
          note={k === 'node' || k === 'domain' ? <InstanceWideLabel /> : null}
        />
      ))}
    </div>
  )
}

function CostWidget() {
  const { t } = useTranslation('dashboards')
  const environment = useEnvironmentScope()
  const project = getProjectScope()
  const q = useUsageReport('mtd')
  if (q.isLoading) return <Skeleton className="h-24 w-full" />
  if (!q.data) return <Muted>{t('widget.noCost')}</Muted>
  if (environment !== '' || project !== '') {
    const groups = environment ? q.data.environments : q.data.projects
    const group = groups.find((g) => g.key === (environment || project))
    return (
      <Stat
        value={formatMoney(group?.total ?? 0, q.data.currency)}
        label={t('widget.scopedCost')}
      />
    )
  }
  const rows = (q.data.tags ?? []).slice(0, COST_ROWS)
  if (rows.length === 0) return <Muted>{t('widget.noCost')}</Muted>
  return (
    <ul className="space-y-1.5 text-sm">
      {rows.map((r) => (
        <li key={r.key} className="flex justify-between gap-3">
          <TruncatedText
            as="span"
            text={r.key === 'untagged' ? t('widget.untagged') : r.key}
            className="truncate"
          />
          <span className="tabular-nums">
            {formatMoney(r.total, q.data.currency)}
          </span>
        </li>
      ))}
    </ul>
  )
}

function AlertWidget({ app }: { app: string }) {
  const { t } = useTranslation('dashboards')
  const q = useAlertRules(app)
  if (q.isLoading) return <Skeleton className="h-12 w-24" />
  if (q.error) return <Muted>{q.error.message}</Muted>
  const rules = q.data ?? []
  const on = rules.filter((r) => r.enabled).length
  return (
    <div className="space-y-2">
      <Stat value={`${on}/${rules.length}`} label={t('widget.rulesEnabled')} />
      {rules.length === 0 ? <Muted>{t('widget.noRules')}</Muted> : null}
    </div>
  )
}

function CapacityWidget({ node }: { node: string }) {
  const { t } = useTranslation('dashboards')
  const nodes = useNodeListOptional()
  const id =
    nodes.data?.find((n) => n.name === node || n.id === node)?.id ?? node
  const q = useNodeCapacityForecast(id)
  if (q.isLoading) return <Skeleton className="h-12 w-full" />
  if (q.error) return <Muted>{q.error.message}</Muted>
  const rows = [
    { key: 'disk' as const, m: q.data?.disk },
    { key: 'memory' as const, m: q.data?.memory },
  ]
  return (
    <div className="flex flex-wrap gap-6">
      {rows.map(({ key, m }) => (
        <Stat
          key={key}
          value={
            m && m.total_bytes > 0
              ? `${Math.round((m.current_used_bytes / m.total_bytes) * 100)}%`
              : t('widget.unknown')
          }
          label={t(`widget.capacity.${key}`)}
          note={<InstanceWideLabel />}
        />
      ))}
    </div>
  )
}

function LinkWidget({ w }: { w: DashboardWidget }) {
  const url = w.url ?? ''
  if (!isHttpUrl(url)) return null
  return (
    <a
      // encodeURI is the escape CodeQL knows; existing %XX and IPv6 brackets stay.
      href={encodeURI(url)
        .replace(/%25([0-9a-f]{2})/gi, '%$1')
        .replace(/%5B/g, '[')
        .replace(/%5D/g, ']')}
      target="_blank"
      rel="noopener noreferrer"
      className="flex items-center justify-between gap-3 rounded-lg border border-border p-3 text-sm transition-colors hover:bg-muted/50"
    >
      <span className="min-w-0">
        <span className="block truncate font-medium text-foreground">
          <ClipReveal text={w.title ?? ''} />
          {w.title ?? ''}
        </span>
        <span className="block truncate text-xs text-muted-foreground">
          <ClipReveal text={new URL(url).host} />
          {new URL(url).host}
        </span>
      </span>
      <ExternalLinkGlassIcon aria-hidden="true" className="size-5 shrink-0" />
    </a>
  )
}

/** Renders the live body of one dashboard widget from the existing telemetry and resource endpoints. */
export function WidgetBody({
  w,
  range,
  withChanges = false,
}: {
  w: DashboardWidget
  range: ResolvedTimeRange
  /** Overlay deploy and config change markers (Query blocks only). */
  withChanges?: boolean
}) {
  const target = w.target?.name ?? ''
  switch (w.type) {
    case 'saved_query':
      return (
        <QueryWidget
          database={target}
          queryId={w.query ?? ''}
          chart={w.metric ?? 'line'}
        />
      )
    case 'metric_chart':
      return <MetricWidget w={w} range={range} withChanges={withChanges} />
    case 'request_percentiles':
      return <TrafficWidget app={target} field="p95" />
    case 'error_rate':
      return <TrafficWidget app={target} field="error" />
    case 'log_tail':
      return <LogWidget w={w} range={range} />
    case 'deploy_timeline':
      return <DeployWidget app={target} />
    case 'resource_counts':
      return <CountsWidget />
    case 'cost':
      return <CostWidget />
    case 'alert_status':
      return <AlertWidget app={target} />
    case 'node_capacity':
      return <CapacityWidget node={target} />
    case 'link':
      return <LinkWidget w={w} />
    case 'fleet_health':
      return <FleetHealthWidget />
    case 'fleet_traffic':
      return <FleetTrafficWidget />
    case 'top_apps':
      return <TopAppsWidget />
    case 'deploy_activity':
      return <DeployActivityWidget />
    case 'fleet_capacity':
      return <FleetCapacityWidget />
    case 'fleet_map':
      return <FleetMapWidget />
    case 'attention':
      return <AttentionWidget />
    case 'cluster_health':
      return <ClusterHealthWidget />
    case 'cluster_nodes':
      return <ClusterNodesWidget />
    case 'cluster_workloads':
      return <ClusterWorkloadsWidget />
    case 'rollout_activity':
      return <RolloutActivityWidget />
    case 'apps_on_clusters':
      return <AppsOnClustersWidget />
    case 'backups_summary':
      return <BackupsSummaryWidget />
    case 'security_summary':
      return <SecuritySummaryWidget />
    case 'slo_summary':
      return <SloSummaryWidget />
    case 'cloud_summary':
      return <CloudSummaryWidget />
    case 'security_findings':
      return <SecurityFindingsWidget />
    case 'certs_expiring':
      return <CertsExpiringWidget />
    case 'backup_runs':
      return <BackupRunsWidget />
    case 'cloud_resources':
      return <CloudResourcesWidget />
    case 'quiet_apps':
      return <QuietAppsWidget />
    case 'up_next':
      return <UpNextWidget />
  }
}

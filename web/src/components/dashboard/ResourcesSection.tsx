import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  BoxGlassIcon,
  DatabaseGlassIcon,
  PackageGlassIcon,
} from '@thesvg/ui-react'
import { Progress as ProgressPrimitive } from '@base-ui/react/progress'
import { Button } from '@/components/ui/button'
import { Badge } from '@/components/ui/badge'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { SkeletonTile, Sparkline } from '@/components/kit'
import { TONE, type Tone } from '../kit/tone'
import { cn } from '@/lib/utils'
import { formatSize } from '../../lib/format'
import { useBrand } from '../../hooks/useBrand'
import {
  rankConsumers,
  ratio,
  type Consumer,
  type ConsumerSort,
  type HostGauge,
  type MemoryBreakdown,
} from '../../lib/fleetResources'
import {
  useDashboardResources,
  type DashboardResources,
} from '../../queries/dashboardResources'
import { allocateWidths, widthClass } from './widthClass'
import { FLOATING_CARD } from './cardStyle'
import { InstanceWideLabel } from './ScopeIndicator'
import { formatCpuNumber, formatCpuPercent } from '../../lib/cpuAlerts'

const TOP_ROWS = 8
const TABLE_CAP = 50
const WARN_RATIO = 0.8
const CRIT_RATIO = 0.92

function gaugeTone(r: number): Tone {
  if (r >= CRIT_RATIO) return 'danger'
  if (r >= WARN_RATIO) return 'warning'
  return 'accent'
}

function Bar({
  value,
  tone,
  label,
}: {
  value: number
  tone: Tone
  label: string
}) {
  return (
    <ProgressPrimitive.Root value={Math.round(value * 100)} aria-label={label}>
      <ProgressPrimitive.Track className="h-1.5 w-full overflow-hidden rounded-full bg-muted">
        <ProgressPrimitive.Indicator
          className={cn('h-full transition-[width]', TONE[tone].solid)}
        />
      </ProgressPrimitive.Track>
    </ProgressPrimitive.Root>
  )
}

// One shared row grid: fixed label column, right aligned unsplittable value,
// bar below, so every card lines up across a grid row.
const GAUGE_ROW =
  'grid grid-cols-[4.5rem_minmax(0,1fr)] items-baseline gap-x-2 gap-y-1 text-xs'

function Gauge({
  label,
  value,
  detail,
  hint,
}: {
  label: string
  value?: number
  detail: string
  hint?: string
}) {
  return (
    <div className={GAUGE_ROW}>
      <TruncatedText text={label} className="text-muted-foreground" />
      <span
        title={hint}
        className="text-right whitespace-nowrap tabular-nums text-foreground"
      >
        {detail}
      </span>
      <div className="col-span-2 h-1.5">
        {value === undefined ? null : (
          <Bar value={value} tone={gaugeTone(value)} label={label} />
        )}
      </div>
    </div>
  )
}

export function HostCard({ host }: { host: HostGauge }) {
  const { t } = useTranslation('dashboard')
  const cpuRatio = host.cpu?.cores
    ? ratio(host.cpu.percent / 100, host.cpu.cores)
    : undefined
  return (
    <div className={cn('space-y-3 p-4', FLOATING_CARD)}>
      <div className="flex flex-wrap items-center gap-x-2 gap-y-1 sm:flex-nowrap">
        <TruncatedText
          as="h3"
          text={host.name}
          className="text-(length:--glinr-type-size-section) leading-(--glinr-type-leading-section) font-(weight:--glinr-type-heading-weight)"
        />
        {host.isLocal ? (
          <Badge variant="outline" className="shrink-0 whitespace-nowrap">
            {t('resources.controlPlane')}
          </Badge>
        ) : null}
      </div>
      {host.cpu ? (
        <Gauge
          label={t('resources.cpu')}
          value={cpuRatio}
          detail={
            host.cpu.cores
              ? t('resources.cpuOfCores', {
                  percent: formatCpuNumber(host.cpu.percent),
                  cores: host.cpu.cores,
                })
              : `${formatCpuNumber(host.cpu.percent)}%`
          }
          hint={t('resources.cpuContainers', {
            percent: formatCpuNumber(host.cpu.percent),
          })}
        />
      ) : null}
      {host.memory ? (
        <Gauge
          label={t('resources.memory')}
          value={ratio(host.memory.usedBytes, host.memory.totalBytes)}
          detail={`${formatSize(host.memory.usedBytes)} / ${formatSize(host.memory.totalBytes)}`}
        />
      ) : null}
      {host.disk ? (
        <Gauge
          label={t('resources.disk')}
          value={ratio(host.disk.usedBytes, host.disk.totalBytes)}
          detail={`${formatSize(host.disk.usedBytes)} / ${formatSize(host.disk.totalBytes)}`}
        />
      ) : null}
      {!host.cpu && !host.memory && !host.disk ? (
        <p className="text-xs text-muted-foreground">
          {t('resources.noReadings')}
        </p>
      ) : null}
    </div>
  )
}

interface Segment {
  key: 'levelrail' | 'apps' | 'databases' | 'other' | 'system' | 'free'
  bytes: number
  className: string
}

function MemoryStack({ breakdown }: { breakdown: MemoryBreakdown }) {
  const { t } = useTranslation('dashboard')
  const brand = useBrand().Name
  const showAttribution =
    breakdown.systemKnown ||
    breakdown.levelrail > 0 ||
    breakdown.otherContainers > 0
  const segments: Segment[] = [
    ...(showAttribution
      ? [
          {
            key: 'levelrail' as const,
            bytes: breakdown.levelrail,
            className: TONE.success.solid,
          },
        ]
      : []),
    { key: 'apps', bytes: breakdown.apps, className: TONE.accent.solid },
    {
      key: 'databases',
      bytes: breakdown.databases,
      className: TONE.info.solid,
    },
    ...(showAttribution
      ? [
          {
            key: 'other' as const,
            bytes: breakdown.otherContainers,
            className: TONE.warning.solid,
          },
        ]
      : []),
    ...(breakdown.systemKnown
      ? [
          {
            key: 'system' as const,
            bytes: breakdown.system,
            className: TONE.neutral.solid,
          },
        ]
      : []),
    { key: 'free', bytes: breakdown.free, className: 'bg-muted' },
  ]
  const widths = allocateWidths(
    segments.map((s) => s.bytes),
    breakdown.totalBytes,
  )
  return (
    <div className={cn('flex-1 space-y-3 p-4', FLOATING_CARD)}>
      <div className="flex items-baseline justify-between gap-2">
        <h3 className="text-(length:--glinr-type-size-section) leading-(--glinr-type-leading-section) font-(weight:--glinr-type-heading-weight)">
          {t('resources.memoryBreakdown')}
        </h3>
        <span className="text-xs tabular-nums text-muted-foreground">
          {formatSize(breakdown.totalBytes)}
        </span>
      </div>
      <div
        role="img"
        aria-label={t('resources.memoryBreakdown')}
        className="flex h-2.5 w-full overflow-hidden rounded-full bg-muted"
      >
        {segments.map((s, i) => (
          <span
            key={s.key}
            className={cn('h-full', s.className, widthClass(widths[i] ?? 0))}
          />
        ))}
      </div>
      <ul className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground">
        {segments.map((s) => (
          <li
            key={s.key}
            title={t(`resources.segmentHelp.${s.key}`, { brand })}
            className="flex items-center gap-1.5"
          >
            <span
              aria-hidden="true"
              className={cn('size-2 rounded-full', s.className)}
            />
            {t(`resources.segment.${s.key}`, { brand })}
            <span className="tabular-nums text-foreground">
              {formatSize(s.bytes)}
            </span>
          </li>
        ))}
      </ul>
    </div>
  )
}

function ConsumerRow({
  c,
  max,
  sort,
}: {
  c: Consumer
  max: number
  sort: ConsumerSort
}) {
  const { t } = useTranslation('dashboard')
  const brand = useBrand().Name
  const value = sort === 'memory' ? c.memoryBytes : c.cpuPercent
  const Icon =
    c.kind === 'app'
      ? PackageGlassIcon
      : c.kind === 'database'
        ? DatabaseGlassIcon
        : BoxGlassIcon
  const content = (
    <>
      <Icon
        aria-label={t(`resources.kind.${c.kind}`)}
        className="size-5 shrink-0 text-muted-foreground"
      />
      <TruncatedText
        as="span"
        text={c.name}
        className="min-w-0 flex-1 truncate text-sm font-medium"
      />
      {c.kind === 'other' ? (
        <Badge variant="warning">{t('resources.notManaged', { brand })}</Badge>
      ) : null}
      <span className="hidden w-16 shrink-0 sm:block">
        {c.spark && c.spark.some((v) => v > 0) ? (
          <Sparkline
            values={c.spark}
            tone="neutral"
            width={64}
            height={18}
            ariaLabel={t('resources.requestTrend', { name: c.name })}
          />
        ) : null}
      </span>
      <span className="w-20 shrink-0 sm:w-28">
        <Bar
          value={ratio(value, max)}
          tone={
            c.kind === 'app'
              ? 'accent'
              : c.kind === 'database'
                ? 'info'
                : 'warning'
          }
          label={c.name}
        />
      </span>
      <span className="w-16 shrink-0 text-right text-xs tabular-nums text-muted-foreground">
        {sort === 'memory'
          ? formatSize(c.memoryBytes)
          : formatCpuPercent(c.cpuPercent)}
      </span>
    </>
  )
  const cls =
    'flex items-center gap-3 px-4 py-2 hover:bg-muted/40 focus-visible:ring-2 focus-visible:ring-ring/60 focus-visible:outline-none'
  if (c.kind === 'other') {
    return (
      <Link to="/settings/containers" className={cls}>
        {content}
      </Link>
    )
  }
  return c.kind === 'app' ? (
    <Link to="/apps/$name" params={{ name: c.name }} className={cls}>
      {content}
    </Link>
  ) : (
    <Link to="/databases/$name" params={{ name: c.name }} className={cls}>
      {content}
    </Link>
  )
}

export function TopConsumers({ consumers }: { consumers: Consumer[] }) {
  const { t } = useTranslation('dashboard')
  const [sort, setSort] = useState<ConsumerSort>('memory')
  const [all, setAll] = useState(false)
  const ranked = rankConsumers(consumers, sort)
  if (ranked.length === 0) return null
  const shown = all ? ranked.slice(0, TABLE_CAP) : ranked.slice(0, TOP_ROWS)
  const first = ranked[0]
  const max = first
    ? sort === 'memory'
      ? first.memoryBytes
      : first.cpuPercent
    : 0
  return (
    <div className={cn('flex flex-col', FLOATING_CARD)}>
      <div className="flex items-center justify-between gap-2 px-4 pt-3 pb-2">
        <h3 className="text-(length:--glinr-type-size-section) leading-(--glinr-type-leading-section) font-(weight:--glinr-type-heading-weight)">
          {t('resources.topConsumers')}
        </h3>
        <div
          role="group"
          aria-label={t('resources.sortBy')}
          className="flex gap-1"
        >
          {(['memory', 'cpu'] as const).map((s) => (
            <Button
              key={s}
              type="button"
              size="sm"
              variant="ghost"
              aria-pressed={sort === s}
              className={cn(
                'h-6 max-sm:-my-1 max-sm:h-8 border border-transparent px-2 text-xs hover:bg-muted/50',
                sort === s &&
                  'border-state-accent bg-state-selected text-foreground',
              )}
              onClick={() => {
                setSort(s)
              }}
            >
              {t(`resources.sort.${s}`)}
            </Button>
          ))}
        </div>
      </div>
      <ul className="divide-y divide-border border-t border-border">
        {shown.map((c) => (
          <li key={`${c.kind}:${c.name}`}>
            <ConsumerRow c={c} max={max} sort={sort} />
          </li>
        ))}
      </ul>
      {ranked.length > TOP_ROWS ? (
        <Button
          type="button"
          size="sm"
          variant="ghost"
          className="m-1 self-start"
          onClick={() => {
            setAll((v) => !v)
          }}
        >
          {all
            ? t('resources.showLess')
            : t('resources.viewAll', { count: ranked.length })}
        </Button>
      ) : null}
    </div>
  )
}

export function ResourcesView({ data }: { data: DashboardResources }) {
  const { t } = useTranslation('dashboard')
  if (data.isPending) {
    return (
      <section aria-label={t('resources.title')} aria-busy="true">
        <SkeletonTile className="h-48" />
      </section>
    )
  }
  const empty =
    data.gauges.length === 0 &&
    data.consumers.length === 0 &&
    data.breakdown === undefined
  if (empty) return null
  const single = data.gauges.length === 1
  const ranked = rankConsumers(data.consumers, 'memory').length > 0
  const hosts = data.gauges.map((g) => <HostCard key={g.id} host={g} />)
  const memory = data.breakdown ? (
    <MemoryStack breakdown={data.breakdown} />
  ) : null
  // With one server its card stacks over the breakdown so no column is left empty.
  const aside = single || memory
  return (
    <section aria-label={t('resources.title')} className="@container space-y-3">
      <div className="flex items-baseline justify-between gap-2">
        <h2 className="text-(length:--glinr-type-size-section) leading-(--glinr-type-leading-section) font-(weight:--glinr-type-heading-weight) text-foreground">
          {t('resources.title')}
        </h2>
        <div className="flex items-baseline gap-3 text-xs text-muted-foreground">
          <InstanceWideLabel />
          {data.gauges.length > 0 ? (
            <span>
              {t('resources.serversLine', { count: data.gauges.length })}
            </span>
          ) : null}
          {data.databaseCount > 0 ? (
            <Link to="/databases" className="hover:text-foreground">
              {t('resources.databasesLine', { count: data.databaseCount })}
            </Link>
          ) : null}
        </div>
      </div>
      {!single && data.gauges.length > 0 ? (
        <div className="grid grid-cols-[repeat(auto-fit,minmax(min(16rem,100%),1fr))] gap-3">
          {hosts}
        </div>
      ) : null}
      <div
        className={cn(
          'grid grid-cols-1 gap-3',
          aside && ranked && '@3xl:grid-cols-[minmax(0,2fr)_minmax(0,3fr)]',
        )}
      >
        {aside ? (
          <div className="flex min-w-0 flex-col gap-3">
            {single ? hosts : null}
            {memory}
          </div>
        ) : null}
        <TopConsumers consumers={data.consumers} />
      </div>
    </section>
  )
}

export function ResourcesSection() {
  return <ResourcesView data={useDashboardResources()} />
}

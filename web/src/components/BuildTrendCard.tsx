import { useUntypedNamespaceT } from '../i18n/untypedNamespaceT'
import { ClockGlassIcon } from '@thesvg/ui-react'
import { InlineDisclosure } from '@/components/ui/inline-disclosure'
import { Skeleton } from '@/components/ui/skeleton'
import { BuildSpeedAdvice } from './BuildSpeedAdvice'
import { AppBuildCacheRow } from './AppBuildCacheRow'
import { formatBuildSeconds } from '../lib/buildDuration'
import { useBuildStats, type BuildRun } from '../queries/buildPerformance'
import { ClipReveal } from '@/components/ui/ClipReveal'

const BAR_W = 6
const BAR_GAP = 2
const CHART_H = 20

function DurationBars({ runs, label }: { runs: BuildRun[]; label: string }) {
  const ordered = [...runs].reverse()
  const max = Math.max(1, ...ordered.map((r) => r.duration_seconds))
  const width = ordered.length * (BAR_W + BAR_GAP)
  return (
    <svg
      role="img"
      aria-label={label}
      viewBox={`0 0 ${width} ${CHART_H}`}
      className="h-5 w-20 shrink-0"
      preserveAspectRatio="none"
    >
      {ordered.map((r, i) => {
        const h = Math.max(2, (Math.max(0, r.duration_seconds) / max) * CHART_H)
        return (
          <rect
            key={`${r.started_at}-${i}`}
            x={i * (BAR_W + BAR_GAP)}
            y={CHART_H - h}
            width={BAR_W}
            height={h}
            rx={1}
            className={
              r.status === 'success' ? 'fill-primary' : 'fill-destructive'
            }
          />
        )
      })}
    </svg>
  )
}

function Stat({ label, value }: { label: string; value: string }) {
  return (
    <div className="flex items-baseline gap-1">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="text-xs font-semibold tabular-nums">{value}</dd>
    </div>
  )
}

// A slim inline summary for the deploy history strip: sparkline and numbers
// when builds exist, one muted line when not. Tips and cache sit in a disclosure.
export function BuildTrendCard({ appName }: { appName: string }) {
  const t = useUntypedNamespaceT('buildPerformance')
  const { data, isPending, error } = useBuildStats(appName)
  if (isPending) {
    return (
      <Skeleton
        role="status"
        aria-label={t('trend.title')}
        className="h-5 w-48"
      />
    )
  }
  const timed = data ? data.trend.succeeded > data.trend.skewed : false

  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
      {error ? (
        <p role="alert" className="text-xs text-muted-foreground">
          {t('trend.loadError')}
        </p>
      ) : null}
      {data && data.trend.builds === 0 ? (
        <p className="min-w-0 truncate text-xs text-muted-foreground">
          <ClipReveal text={t('trend.empty')} />
          {t('trend.emptyShort')}
        </p>
      ) : null}
      {data && data.trend.builds > 0 ? (
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
          <ClockGlassIcon
            aria-hidden="true"
            className="size-5 text-muted-foreground"
          />
          <DurationBars
            runs={data.runs}
            label={t('trend.chartLabel', { count: data.runs.length })}
          />
          <dl className="flex flex-wrap items-center gap-x-3 gap-y-0.5">
            <Stat
              label={t('trend.p50')}
              value={
                timed
                  ? formatBuildSeconds(data.trend.p50_seconds)
                  : t('trend.none')
              }
            />
            <Stat
              label={t('trend.p95')}
              value={
                timed
                  ? formatBuildSeconds(data.trend.p95_seconds)
                  : t('trend.none')
              }
            />
            <Stat
              label={t('trend.cacheHit')}
              value={
                data.trend.cache_known
                  ? `${Math.round(data.trend.cache_hit_ratio * 100)}%`
                  : t('trend.none')
              }
            />
            <Stat
              label={t('trend.failures')}
              value={String(data.trend.failed + data.trend.timed_out)}
            />
          </dl>
        </div>
      ) : null}
      <InlineDisclosure
        lazy
        summary={t('speed.title')}
        className="text-xs [&:has([aria-expanded=true])]:basis-full"
      >
        <div className="space-y-3">
          {data && data.trend.builds > 0 ? (
            <p className="text-xs text-muted-foreground">
              {t('trend.footnote', { count: data.trend.builds })}
              {data.trend.skewed > 0
                ? ` ${t('trend.skewed', { count: data.trend.skewed })}`
                : ''}
            </p>
          ) : null}
          <BuildSpeedAdvice appName={appName} />
          <AppBuildCacheRow appName={appName} />
        </div>
      </InlineDisclosure>
    </div>
  )
}

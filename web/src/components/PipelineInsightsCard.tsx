import { NativeSelect } from '@/components/ui/native-select'
import { EmptyState } from '@/components/ui/empty-state'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ChartLineGlassIcon, InboxGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Skeleton } from '@/components/ui/skeleton'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { LoadError } from './LoadError'
import { formatCostMicros } from '../lib/pipelineStatus'
import { usePipelineInsights } from '../queries/pipelineUx'
import type { PipelineRunPoint } from '../queries/pipelineUx'
import type { Pipeline } from '../types/pipelines'

const BAR_W = 8
const BAR_GAP = 3
const CHART_H = 48

function TrendBars({
  points,
  label,
}: {
  points: PipelineRunPoint[]
  label: string
}) {
  const max = Math.max(1, ...points.map((p) => p.duration_seconds))
  const width = points.length * (BAR_W + BAR_GAP)
  return (
    <svg
      role="img"
      aria-label={label}
      viewBox={`0 0 ${width} ${CHART_H}`}
      className="h-12 w-full max-w-md"
      preserveAspectRatio="none"
    >
      {points.map((p, i) => {
        const h = Math.max(2, (Math.max(0, p.duration_seconds) / max) * CHART_H)
        return (
          <rect
            key={p.run_id}
            x={i * (BAR_W + BAR_GAP)}
            y={CHART_H - h}
            width={BAR_W}
            height={h}
            rx={1}
            className={
              p.status === 'succeeded' ? 'fill-primary' : 'fill-destructive'
            }
          >
            <title>{`#${p.number} ${secs(p.duration_seconds)}`}</title>
          </rect>
        )
      })}
    </svg>
  )
}

function secs(n: number): string {
  if (n < 60) {
    return `${n}s`
  }
  return `${Math.floor(n / 60)}m ${n % 60}s`
}

export function PipelineInsightsCard({
  appName,
  pipelines,
}: {
  appName: string
  pipelines: Pipeline[]
}) {
  const { t } = useTranslation('pipelines')
  const [picked, setPicked] = useState('')
  const name = picked || pipelines[0]?.name || ''
  const { data, isLoading, error, refetch } = usePipelineInsights(appName, name)
  if (pipelines.length === 0) {
    return null
  }
  return (
    <section className="rounded-lg border border-border p-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h2 className="flex items-center gap-1.5 text-sm font-semibold text-foreground">
          <ChartLineGlassIcon
            className="size-5 text-muted-foreground"
            aria-hidden="true"
          />
          {t('insights.title')}
        </h2>
        {pipelines.length > 1 ? (
          <NativeSelect
            aria-label={t('insights.pipeline')}
            value={name}
            onChange={(e) => setPicked(e.target.value)}
          >
            {pipelines.map((p) => (
              <option key={p.id} value={p.name}>
                {p.name}
              </option>
            ))}
          </NativeSelect>
        ) : null}
      </div>
      <div className="mt-3 space-y-4">
        {isLoading ? (
          <Skeleton className="h-16 w-full" />
        ) : error ? (
          <LoadError
            title={t('insights.loadFailed')}
            error={error}
            onRetry={() => {
              void refetch()
            }}
          />
        ) : !data || data.jobs.length === 0 ? (
          <EmptyState
            compact
            icon={<InboxGlassIcon className="size-5" />}
            title={t('insights.empty')}
          />
        ) : (
          <>
            {data.trend.length > 1 ? (
              <div className="space-y-1">
                <p className="text-xs font-medium text-muted-foreground">
                  {t('insights.trendTitle')}
                </p>
                <TrendBars
                  points={data.trend}
                  label={t('insights.trendLabel', { count: data.trend.length })}
                />
                {data.rate_micros && data.cost_micros ? (
                  <p className="text-xs text-muted-foreground">
                    {t('insights.costTrend', {
                      cost: formatCostMicros(data.cost_micros),
                      rate: formatCostMicros(data.rate_micros),
                    })}
                  </p>
                ) : null}
                {Math.abs(data.trend_percent) >= 1 ? (
                  <p
                    className={
                      data.trend_percent > 20
                        ? 'text-xs text-destructive'
                        : 'text-xs text-muted-foreground'
                    }
                  >
                    {t(
                      data.trend_percent > 0
                        ? 'insights.trendSlower'
                        : 'insights.trendFaster',
                      { percent: Math.abs(Math.round(data.trend_percent)) },
                    )}
                  </p>
                ) : null}
              </div>
            ) : null}
            <Table
              aria-label={t('a11y.tables.pipelineInsights', { ns: 'common' })}
            >
              <TableHeader>
                <TableRow>
                  <TableHead>{t('insights.job')}</TableHead>
                  <TableHead>{t('insights.runs')}</TableHead>
                  <TableHead>{t('insights.failRate')}</TableHead>
                  <TableHead>{t('insights.p50')}</TableHead>
                  <TableHead>{t('insights.last')}</TableHead>
                  <TableHead />
                </TableRow>
              </TableHeader>
              <TableBody>
                {data.jobs.map((j) => (
                  <TableRow key={j.job} className="tabular-nums">
                    <TableCell className="font-medium text-foreground">
                      {j.job}
                    </TableCell>
                    <TableCell>{j.runs}</TableCell>
                    <TableCell>{Math.round(j.failure_rate * 100)}%</TableCell>
                    <TableCell>{secs(j.p50_seconds)}</TableCell>
                    <TableCell>{secs(j.last_seconds)}</TableCell>
                    <TableCell>
                      {j.flaky ? (
                        <Badge variant="warning" title={j.flaky_reason}>
                          {t('insights.flaky')}
                        </Badge>
                      ) : null}
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
            {data.steps.length > 0 ? (
              <div>
                <p className="mb-1 text-xs font-medium text-muted-foreground">
                  {t('insights.stepsTitle')}
                </p>
                <Table
                  aria-label={t('a11y.tables.pipelineInsights', {
                    ns: 'common',
                  })}
                >
                  <TableHeader>
                    <TableRow>
                      <TableHead>{t('insights.step')}</TableHead>
                      <TableHead>{t('insights.runs')}</TableHead>
                      <TableHead>{t('insights.failRate')}</TableHead>
                      <TableHead>{t('insights.p50')}</TableHead>
                      <TableHead />
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {data.steps.map((st) => (
                      <TableRow
                        key={`${st.job}/${st.step}`}
                        className="tabular-nums"
                      >
                        <TableCell className="font-medium text-foreground">
                          {st.job}/{st.step}
                        </TableCell>
                        <TableCell>{st.runs}</TableCell>
                        <TableCell>
                          {Math.round(st.failure_rate * 100)}%
                        </TableCell>
                        <TableCell>{secs(st.p50_seconds)}</TableCell>
                        <TableCell>
                          {st.flaky ? (
                            <Badge variant="warning" title={st.flaky_reason}>
                              {t('insights.flaky')}
                            </Badge>
                          ) : null}
                        </TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              </div>
            ) : null}
            {data.diff.length > 0 ? (
              <div>
                <p className="mb-1 text-xs font-medium text-muted-foreground">
                  {t('insights.diffTitle')}
                </p>
                <Table
                  aria-label={t('a11y.tables.pipelineSlowSteps', {
                    ns: 'common',
                  })}
                >
                  <TableHeader>
                    <TableRow>
                      <TableHead>{t('insights.job')}</TableHead>
                      <TableHead>{t('insights.before')}</TableHead>
                      <TableHead>{t('insights.now')}</TableHead>
                      <TableHead>{t('insights.change')}</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {data.diff.map((d) => (
                      <TableRow key={d.job} className="tabular-nums">
                        <TableCell className="font-medium text-foreground">
                          {d.job}
                        </TableCell>
                        <TableCell>{secs(d.baseline_seconds)}</TableCell>
                        <TableCell>{secs(d.current_seconds)}</TableCell>
                        <TableCell
                          className={
                            d.delta_percent > 20
                              ? 'text-destructive'
                              : 'text-muted-foreground'
                          }
                        >
                          {d.delta_seconds > 0 ? '+' : ''}
                          {d.delta_seconds}s ({Math.round(d.delta_percent)}%)
                        </TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              </div>
            ) : null}
          </>
        )}
      </div>
    </section>
  )
}

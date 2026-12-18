import { useMemo, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { PlusGlassIcon, PowerGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { WidgetBody } from '@/components/dashboards/WidgetBody'
import { TONE } from '@/components/kit/tone'
import { formatDateTime } from '@/lib/formatDate'
import { mergeMetricSeries } from '@/lib/metricChart'
import { metricAlertPrefill } from '@/lib/queryAlertPrefill'
import { QueryAlertAction } from './QueryAlertAction'
import { resolveTimeRange } from '@/lib/timeRange'
import { cn } from '@/lib/utils'
import { useAppChanges } from '@/queries/appChanges'
import { useMetricSeries } from '@/queries/metrics'
import type { MetricName } from '@/types/metrics'
import { useEnableTracing, useTraces, useTracing } from '@/queries/traces'
import {
  asRangeKey,
  changesBlock,
  metricBlock,
  type PinnedBlock,
} from '@/queries/queryBlocks'

const SINCE_MINUTES: Record<string, number> = {
  '15m': 15,
  '1h': 60,
  '24h': 1440,
}

interface PinProps {
  onPin: (b: PinnedBlock) => void
}

function PinButton({
  block,
  onPin,
  disabled,
}: PinProps & { block: PinnedBlock; disabled?: boolean }) {
  const { t } = useTranslation('query')
  return (
    <Button
      size="sm"
      variant="outline"
      disabled={disabled}
      onClick={() => onPin(block)}
    >
      <PlusGlassIcon size="1.4em" aria-hidden="true" />
      {t('blocks.pin')}
    </Button>
  )
}

function BlockShell({
  title,
  action,
  children,
}: {
  title: string
  action?: ReactNode
  children: ReactNode
}) {
  return (
    <section
      aria-label={title}
      className="flex flex-col gap-2 rounded-glinr-group border border-border p-3"
    >
      <div className="flex items-center justify-between gap-2">
        <h2 className="text-sm font-medium">{title}</h2>
        {action}
      </div>
      {children}
    </section>
  )
}

/** MetricsBlock reuses the dashboard metric widget so charts match everywhere. */
export function MetricsBlock({
  app,
  metric,
  since,
  at,
  onPin,
}: PinProps & { app: string; metric: string; since: string; at: number }) {
  const { t } = useTranslation('query')
  const range = useMemo(
    () => resolveTimeRange(asRangeKey(since), new Date(at)),
    [since, at],
  )
  const block = metricBlock(app, metric)
  // Same params as the chart, so this reads the chart's cached query.
  const series = useMetricSeries(app, metric as MetricName, {
    from: range.from,
    to: range.to,
    step: range.step,
  })
  const rows = mergeMetricSeries(series.data, undefined)
  const hasData = rows.length > 0
  const prefill = metricAlertPrefill(
    app,
    metric,
    rows.flatMap((r) => (typeof r.primary === 'number' ? [r.primary] : [])),
  )
  return (
    <BlockShell
      title={t('blocks.metrics', { app })}
      action={
        <div className="flex items-center gap-2">
          <QueryAlertAction
            target={
              prefill
                ? {
                    kind: 'metric',
                    appName: prefill.appName,
                    values: prefill.values,
                  }
                : null
            }
            disabledReason={t('alert.noMetric')}
          />
          <PinButton block={block} onPin={onPin} disabled={!hasData} />
        </div>
      }
    >
      <WidgetBody
        w={{ ...block, id: block.key, type: 'metric_chart' }}
        range={range}
        withChanges
      />
    </BlockShell>
  )
}

/** TracesBlock only lists spans for apps with OTLP on; otherwise it offers to turn it on. */
export function TracesBlock({ app, since }: { app: string; since: string }) {
  const { t } = useTranslation('query')
  const tracing = useTracing(app)
  const enable = useEnableTracing(app)
  const on = tracing.data?.enabled === true
  const traces = useTraces(app, {
    errorsOnly: false,
    minMs: 0,
    windowMinutes: SINCE_MINUTES[since] ?? 60,
  })
  if (tracing.isError) {
    return (
      <p role="alert" className="text-sm text-tone-danger">
        {t('error')}
      </p>
    )
  }
  if (!tracing.data) {
    return (
      <p role="status" className="text-sm text-muted-foreground">
        {t('loading')}
      </p>
    )
  }
  if (!on) {
    return (
      <div className="flex flex-col gap-2">
        <EmptyState
          kind="permission"
          icon={<PowerGlassIcon size="1.4em" />}
          title={t('off.traces.title', { app })}
          description={t('off.traces.body')}
          action={
            <Button
              size="sm"
              disabled={enable.isPending}
              onClick={() => enable.mutate()}
            >
              {enable.isPending ? t('off.enabling') : t('off.traces.action')}
            </Button>
          }
        />
        {enable.isError ? (
          <p role="alert" className="text-sm text-tone-danger">
            {t('off.error')}
          </p>
        ) : null}
      </div>
    )
  }
  const rows = traces.data ?? []
  return (
    <BlockShell title={t('blocks.traces', { app })}>
      {traces.isError ? (
        <p role="alert" className="text-sm text-tone-danger">
          {t('error')}
        </p>
      ) : rows.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('empty.title')}</p>
      ) : (
        <ul className="divide-y divide-border text-sm">
          {rows.map((r) => (
            <li
              key={r.trace_id}
              className="flex flex-wrap items-baseline gap-x-3 py-1.5"
            >
              <span className="whitespace-nowrap text-muted-foreground">
                {formatDateTime(r.start_ns / 1e6)}
              </span>
              <span className="font-mono text-xs">{r.root_name}</span>
              <span className="whitespace-nowrap">
                {Math.round(r.duration_ns / 1e6)} ms
              </span>
              <span className="text-muted-foreground">
                {t('blocks.spans', { count: r.spans })}
              </span>
              {r.errors > 0 ? (
                <span className={cn(TONE.danger.text)}>
                  {t('blocks.errors', { count: r.errors })}
                </span>
              ) : null}
            </li>
          ))}
        </ul>
      )}
    </BlockShell>
  )
}

/** ChangesBlock lists deploys, config and scaling changes as markers for the window. */
export function ChangesBlock({ app, onPin }: PinProps & { app: string }) {
  const { t } = useTranslation('query')
  const q = useAppChanges(app, '')
  const rows = q.data?.changes ?? []
  return (
    <BlockShell
      title={t('blocks.changes', { app })}
      action={
        <PinButton
          block={changesBlock(app)}
          onPin={onPin}
          disabled={rows.length === 0}
        />
      }
    >
      {q.isError ? (
        <p role="alert" className="text-sm text-tone-danger">
          {t('error')}
        </p>
      ) : q.isLoading ? (
        <p role="status" className="text-sm text-muted-foreground">
          {t('loading')}
        </p>
      ) : rows.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('blocks.noChanges')}</p>
      ) : (
        <ul className="divide-y divide-border text-sm">
          {rows.map((c) => (
            <li
              key={`${c.at}-${c.kind}-${c.title}`}
              className="flex flex-wrap items-baseline gap-x-3 py-1.5"
            >
              <span className="whitespace-nowrap text-muted-foreground">
                {formatDateTime(c.at)}
              </span>
              <span className="font-medium">{c.kind}</span>
              <span>{c.title}</span>
              <span className="text-muted-foreground">{c.actor}</span>
            </li>
          ))}
        </ul>
      )}
    </BlockShell>
  )
}

// ref: 193dda5387fb

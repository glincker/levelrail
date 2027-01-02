import { useTranslation } from 'react-i18next'
import { useMemo, useState } from 'react'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import type { ChartRow } from '../lib/metricChart'
import { chartSlot } from '../lib/chartPalette'
import { useModelUsage } from '../queries/modelKeys'
import type { ModelUsagePoint } from '../types/models'
import { LazyMetricChartCard as MetricChartCard } from './LazyMetricChartCard'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { formatNumber } from '@/lib/formatDate'

const WINDOWS = [
  { label: '24h', hours: 24 },
  { label: '7d', hours: 168 },
] as const

const REQUEST_COLOR = chartSlot.requests
const TOKEN_COLOR = chartSlot.network
const TTFT_COLOR = chartSlot.latency

function rowsOf(
  series: ModelUsagePoint[],
  primary: (p: ModelUsagePoint) => number,
  secondary?: (p: ModelUsagePoint) => number,
): ChartRow[] {
  return series.map((p) => ({
    t: new Date(p.hour).getTime(),
    primary: primary(p),
    secondary: secondary?.(p),
  }))
}

function Stat({ label, value }: { label: string; value: string }) {
  return (
    <div className="rounded-md border border-border p-2">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="font-mono text-sm font-medium">{value}</dd>
    </div>
  )
}

export function ModelUsageCard({ modelName }: { modelName: string }) {
  const { t: tc } = useTranslation('common')
  const tm = useUntypedNamespaceT('models')
  const [hours, setHours] = useState<number>(WINDOWS[0].hours)
  const usage = useModelUsage(modelName, hours)
  const report = usage.data
  const range = useMemo(
    () => ({
      from: report ? new Date(report.from) : new Date(),
      to: report ? new Date(report.to) : new Date(),
    }),
    [report],
  )
  const series = report?.series ?? []
  const t = report?.totals
  const errors = t ? t.status_4xx + t.status_5xx : 0

  return (
    <section aria-label={tm('usage.title')} className="space-y-3">
      <div className="flex flex-wrap items-center justify-between">
        <h3 className="text-sm font-semibold">{tm('usage.title')}</h3>
        <div role="group" aria-label={tm('usage.title')} className="flex gap-1">
          {WINDOWS.map((w) => (
            <Button
              key={w.hours}
              size="sm"
              aria-pressed={hours === w.hours}
              variant={hours === w.hours ? 'secondary' : 'ghost'}
              onClick={() => {
                setHours(w.hours)
              }}
            >
              {w.label}
            </Button>
          ))}
        </div>
      </div>
      {usage.isPending ? (
        <Skeleton className="h-24 w-full" />
      ) : usage.error ? (
        <p className="text-sm text-destructive">{usage.error.message}</p>
      ) : t ? (
        <>
          <dl className="grid grid-cols-2 gap-2 sm:grid-cols-4">
            <Stat
              label={tm('usage.requests')}
              value={formatNumber(t.requests)}
            />
            <Stat
              label={tm('usage.tokensInOut')}
              value={`${formatNumber(t.input_tokens)} / ${formatNumber(t.output_tokens)}`}
            />
            <Stat
              label={tm('usage.errorsLimited')}
              value={`${formatNumber(errors)} (${formatNumber(t.rate_limited)})`}
            />
            <Stat
              label={tm('usage.avgFirstByte')}
              value={`${String(t.avg_ttft_ms)} ms`}
            />
          </dl>
          <MetricChartCard
            title={tm('usage.requestsAndErrors')}
            unit="count"
            primaryLabel={tm('usage.requests')}
            primaryColor={REQUEST_COLOR}
            secondaryLabel={tm('usage.errors')}
            secondaryColor={chartSlot.errors}
            rows={rowsOf(
              series,
              (p) => p.requests,
              (p) => p.status_4xx + p.status_5xx,
            )}
            range={range}
            isLoading={false}
          />
          <MetricChartCard
            title={tm('usage.tokens')}
            unit="count"
            primaryLabel={tm('usage.input')}
            primaryColor={TOKEN_COLOR}
            secondaryLabel={tm('usage.output')}
            secondaryColor={REQUEST_COLOR}
            rows={rowsOf(
              series,
              (p) => p.input_tokens,
              (p) => p.output_tokens,
            )}
            range={range}
            isLoading={false}
          />
          <MetricChartCard
            title={tm('usage.firstByte')}
            unit="seconds"
            primaryLabel={tm('usage.average')}
            primaryColor={TTFT_COLOR}
            rows={rowsOf(series, (p) => p.avg_ttft_ms / 1000)}
            range={range}
            isLoading={false}
          />
          <div className="overflow-x-auto">
            <table
              aria-label={tc('a11y.tables.modelUsage')}
              className="w-full text-left text-xs"
            >
              <thead className="text-muted-foreground">
                <tr>
                  <th className="py-1 font-medium">{tm('usage.key')}</th>
                  <th className="py-1 font-medium">{tm('usage.requests')}</th>
                  <th className="py-1 font-medium">{tm('usage.errors')}</th>
                  <th className="py-1 font-medium">
                    {tm('usage.tokensInOut')}
                  </th>
                </tr>
              </thead>
              <tbody>
                {report.keys.map((k) => (
                  <tr key={k.key_id} className="border-t border-border">
                    <td className="py-1">{k.name}</td>
                    <td className="py-1 font-mono">{k.requests}</td>
                    <td className="py-1 font-mono">
                      {k.status_4xx + k.status_5xx}
                    </td>
                    <td className="py-1 font-mono">
                      {k.input_tokens} / {k.output_tokens}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <p className="text-xs text-muted-foreground">{report.note}</p>
        </>
      ) : null}
    </section>
  )
}

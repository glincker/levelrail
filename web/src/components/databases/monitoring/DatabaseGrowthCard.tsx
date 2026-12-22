import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { EngineMark } from '@/components/EngineMark'
import { LazyMetricChartCard as MetricChartCard } from '@/components/LazyMetricChartCard'
import { SegmentedControl } from '@/components/ui/segmented-control'
import { chartSeries } from '@/lib/chartPalette'
import { growthMovers, growthRows } from '@/lib/databaseGrowth'
import { formatMetricValue } from '@/lib/metricChart'
import {
  GROWTH_RANGES,
  useDatabaseGrowth,
  type GrowthRange,
} from '../../../queries/databaseGrowth'
import { TruncatedText } from '@/components/ui/TruncatedText'

const ENGINES = new Set(['postgres', 'mysql', 'mariadb'])
const TOP_MOVERS = 5

export function DatabaseGrowthCard({
  databaseName,
  engine,
}: {
  databaseName: string
  engine: string
}) {
  const { t } = useTranslation('dbMonitoring')
  const [days, setDays] = useState<GrowthRange>(30)
  const supported = ENGINES.has(engine)
  const { data, isLoading, error } = useDatabaseGrowth(
    supported ? databaseName : '',
    days,
  )
  const rows = useMemo(() => growthRows(data?.series ?? []), [data])
  const movers = useMemo(
    () => growthMovers(data?.series ?? [], TOP_MOVERS),
    [data],
  )
  if (!supported) return null
  const first = rows[0]
  const last = rows[rows.length - 1]
  const range = {
    from: first ? new Date(first.t) : new Date(0),
    to: last ? new Date(last.t) : new Date(0),
  }

  return (
    <section className="flex flex-col gap-2" aria-label={t('growth.title')}>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 className="flex items-center gap-2 text-sm font-medium">
          <EngineMark engine={engine} className="size-5" />
          {t('growth.title')}
        </h2>
        <SegmentedControl<`${GrowthRange}`>
          aria-label={t('growth.range')}
          value={`${days}`}
          options={GROWTH_RANGES.map((d) => ({
            value: `${d}` as const,
            label: t('growth.days', { count: d }),
          }))}
          onValueChange={(v) => {
            setDays(Number(v) as GrowthRange)
          }}
        />
      </div>
      {!isLoading && !error && rows.length === 0 ? (
        <p className="text-xs text-muted-foreground">
          {t('growth.empty', { minutes: data?.interval_minutes ?? 0 })}
        </p>
      ) : (
        <MetricChartCard
          title={t('growth.chart')}
          unit="bytes"
          primaryLabel={t('growth.tables')}
          primaryColor={chartSeries[0]}
          secondaryLabel={t('growth.indexes')}
          secondaryColor={chartSeries[1]}
          rows={rows}
          range={range}
          isLoading={isLoading}
          error={error}
        />
      )}
      {movers.length > 0 ? (
        <ul className="divide-y divide-border rounded-lg border border-border text-xs">
          {movers.map((m) => (
            <li
              key={m.key}
              className="flex items-center justify-between gap-3 px-3 py-1.5"
            >
              <TruncatedText
                as="span"
                text={m.key}
                className="min-w-0 truncate font-mono"
              />
              <span className="shrink-0 tabular-nums text-muted-foreground">
                {formatMetricValue('bytes', m.latest)}
                {' / '}
                {m.delta < 0 ? '-' : '+'}
                {formatMetricValue('bytes', Math.abs(m.delta))}
              </span>
            </li>
          ))}
        </ul>
      ) : null}
    </section>
  )
}

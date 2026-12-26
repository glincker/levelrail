import { useTranslation } from 'react-i18next'
import { InfoTip, MetricTile, SkeletonTile, StatusPill } from '@/components/kit'
import {
  formatEngineMetric,
  healthTone,
  seriesTone,
  visibleSeries,
} from '../../lib/engineMetrics'
import { useModelEngineMetrics } from '../../queries/modelEngineMetrics'
import type { EngineMetricSeries } from '../../types/models'

const WINDOW_HOURS = 1

function UnavailableTile({
  series,
  engine,
}: {
  series: EngineMetricSeries
  engine: string
}) {
  const { t } = useTranslation('models')
  return (
    <div
      data-testid="metric-unavailable"
      className="flex flex-col gap-2 rounded-xl border border-dashed border-border p-4"
    >
      <span className="text-xs text-muted-foreground">{series.label}</span>
      <span className="text-sm text-muted-foreground">
        {t('engine.unavailable', { engine })}
      </span>
    </div>
  )
}

function SeriesTile({ series }: { series: EngineMetricSeries }) {
  const { t } = useTranslation('models')
  const shown =
    series.latest === null
      ? { value: t('engine.noData') }
      : formatEngineMetric(series.latest, series.unit)
  return (
    <MetricTile
      label={series.label}
      value={shown.value}
      unit={shown.unit}
      tone={seriesTone(series)}
      series={
        series.points.length > 1 ? series.points.map((p) => p.v) : undefined
      }
    />
  )
}

export function ModelEnginePanel({
  modelName,
  engine,
}: {
  modelName: string
  engine: string
}) {
  const { t } = useTranslation('models')
  const { data, isPending, error } = useModelEngineMetrics(
    modelName,
    WINDOW_HOURS,
  )
  return (
    <section aria-label={t('engine.title')} className="space-y-3">
      <div className="flex items-center gap-2">
        <h3 className="text-sm font-semibold">{t('engine.title')}</h3>
        {data ? (
          <StatusPill
            tone={healthTone(data.health)}
            label={t(`engine.health.${data.health.state}`)}
            title={data.health.summary}
          />
        ) : null}
        {data ? <InfoTip label={t('engine.about')}>{data.note}</InfoTip> : null}
      </div>
      {isPending ? (
        <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
          <SkeletonTile />
          <SkeletonTile />
          <SkeletonTile />
        </div>
      ) : error ? (
        <p role="alert" className="text-sm text-destructive">
          {error.message}
        </p>
      ) : (
        <>
          {data.health.reasons.map((r) => (
            <p key={r} className="text-sm text-muted-foreground">
              {r}
            </p>
          ))}
          <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
            {visibleSeries(data.series).map((s) =>
              s.supported ? (
                <SeriesTile key={s.id} series={s} />
              ) : (
                <UnavailableTile key={s.id} series={s} engine={engine} />
              ),
            )}
          </div>
          <p className="text-xs text-muted-foreground">{t('engine.window')}</p>
        </>
      )}
    </section>
  )
}

import { useTranslation } from 'react-i18next'
import { formatDateTime } from '@/lib/formatDate'
import { ApiError } from '../../lib/apiError'
import { useNasHistory, type NasHealthSample } from '../../queries/nas'
import { type TimeBox } from '../kit/sparkPath'
import { seriesPath } from './nasSeries'

const WIDTH = 300
const HEIGHT = 60
const UNREACHABLE_SHOWN = 5

type Metric = 'max_disk_temp_c' | 'max_volume_used_percent'

function Trend({
  samples,
  metric,
  max,
}: Readonly<{ samples: NasHealthSample[]; metric: Metric; max: number }>) {
  const { t } = useTranslation('nas')
  const values = samples.flatMap((s) => {
    const v = s[metric]
    return s.reachable && v ? [v] : []
  })
  const latest = values.at(-1)
  const summary =
    latest === undefined
      ? t('history.noValues')
      : t(`history.${metric}.summary`, {
          latest,
          min: Math.min(...values),
          max: Math.max(...values),
        })
  const box: TimeBox = {
    from: Date.parse(samples[0]?.checked_at ?? ''),
    to: Date.parse(samples.at(-1)?.checked_at ?? ''),
    max,
    width: WIDTH,
    height: HEIGHT,
  }
  return (
    <figure className="min-w-0 flex-1 basis-64">
      <figcaption className="text-sm font-medium">
        {t(`history.${metric}.title`)}
      </figcaption>
      <svg
        viewBox={`-2 -2 ${String(WIDTH + 4)} ${String(HEIGHT + 4)}`}
        preserveAspectRatio="none"
        role="img"
        aria-label={summary}
        className="h-16 w-full text-(--glinr-accent-solid)"
      >
        <path
          d={seriesPath(samples, metric, box)}
          fill="none"
          stroke="currentColor"
          strokeWidth={2}
          strokeLinecap="round"
          vectorEffect="non-scaling-stroke"
        />
      </svg>
      <p className="text-xs text-muted-foreground tabular-nums">{summary}</p>
    </figure>
  )
}

export function NasHistoryCard({ host }: Readonly<{ host: string }>) {
  const { t } = useTranslation('nas')
  const history = useNasHistory(host)
  if (history.error instanceof ApiError && history.error.status === 403) {
    return null
  }
  const samples = [...(history.data ?? [])].reverse()
  const down = samples.filter((s) => !s.reachable).reverse()
  const hottest = Math.max(1, ...samples.map((s) => s.max_disk_temp_c ?? 0))
  return (
    <section
      aria-label={t('history.title')}
      className="glinr-surface flex flex-col gap-3 p-(--glinr-card-pad)"
    >
      <h2 className="text-base font-semibold">{t('history.title')}</h2>
      {history.error ? (
        <p role="alert" className="text-sm text-tone-danger">
          {t('history.loadError', { message: history.error.message })}
        </p>
      ) : history.isPending ? (
        <p className="text-sm text-muted-foreground">{t('checking')}</p>
      ) : samples.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('history.empty')}</p>
      ) : (
        <>
          <p className="text-xs text-muted-foreground">
            {t('history.range', {
              from: formatDateTime(new Date(samples[0]?.checked_at ?? '')),
              to: formatDateTime(new Date(samples.at(-1)?.checked_at ?? '')),
            })}
          </p>
          <div className="flex flex-wrap gap-4">
            <Trend samples={samples} metric="max_disk_temp_c" max={hottest} />
            <Trend
              samples={samples}
              metric="max_volume_used_percent"
              max={100}
            />
          </div>
          {down.length === 0 ? (
            <p className="text-sm text-muted-foreground">
              {t('history.alwaysReachable')}
            </p>
          ) : (
            <div className="text-sm">
              <p>{t('history.unreachable', { count: down.length })}</p>
              <ul className="list-disc pl-5 text-muted-foreground">
                {down.slice(0, UNREACHABLE_SHOWN).map((s) => (
                  <li key={s.checked_at}>
                    {formatDateTime(new Date(s.checked_at))}
                  </li>
                ))}
              </ul>
              {down.length > UNREACHABLE_SHOWN ? (
                <p className="text-xs text-muted-foreground">
                  {t('history.more', {
                    count: down.length - UNREACHABLE_SHOWN,
                  })}
                </p>
              ) : null}
            </div>
          )}
        </>
      )}
    </section>
  )
}

// ref: 2fe82e07d83b

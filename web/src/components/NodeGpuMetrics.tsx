import { useTranslation } from 'react-i18next'
import { Sparkline } from '@/components/kit/Sparkline'
import { useGpuMetrics } from '../queries/gpuMetrics'

// GPU charts of one server; hidden where no GPU is recorded.
export function NodeGpuMetrics({ nodeId }: Readonly<{ nodeId: string }>) {
  const { t, i18n } = useTranslation('gpuMetrics')
  const { data } = useGpuMetrics(nodeId)
  if (!data?.available) return null
  const format = new Intl.NumberFormat(i18n.language, {
    maximumFractionDigits: 0,
  })

  return (
    <section className="space-y-3 rounded-lg border border-border p-4">
      <h3 className="text-sm font-medium">{t('title')}</h3>
      <ul className="grid gap-3 sm:grid-cols-3">
        {data.metrics.map((m) => (
          <li key={m.metric} className="space-y-1">
            <p className="text-xs text-muted-foreground">
              {t(`metric.${m.metric}`)}
            </p>
            <p className={m.warn ? 'text-tone-danger text-lg' : 'text-lg'}>
              {format.format(m.latest)}
            </p>
            <Sparkline
              values={m.values}
              width="fill"
              tone={m.warn ? 'danger' : 'neutral'}
              ariaLabel={t(`metric.${m.metric}`)}
            />
            {m.warn ? (
              <p className="text-tone-danger text-xs">
                {t(`warn.${m.metric}`, { threshold: m.threshold })}
              </p>
            ) : null}
          </li>
        ))}
      </ul>
      {data.processes.length ? (
        <ul className="text-xs">
          {data.processes.map((p) => (
            <li key={p.container}>
              {t('holds', {
                name: p.container,
                mib: format.format(p.vram_mib),
              })}
            </li>
          ))}
        </ul>
      ) : null}
    </section>
  )
}

// ref: 1af735003cff

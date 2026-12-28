import { useTranslation } from 'react-i18next'
import { Sparkline } from '@/components/kit/Sparkline'
import { ApiError } from '../../lib/apiError'
import { LoadError } from '../LoadError'
import { useHostIo } from '../../queries/hostIo'

// Disk and interface signals of one server; hidden where nothing is recorded.
export function HostIoCharts({ nodeId }: Readonly<{ nodeId: string }>) {
  const { t, i18n } = useTranslation('hostIo')
  const { data, error, refetch } = useHostIo(nodeId)
  if (!data && error) {
    if (error instanceof ApiError && [403, 501].includes(error.status)) {
      return null
    }
    return (
      <section className="rounded-lg border border-border p-4">
        <LoadError
          title={t('title')}
          error={error}
          onRetry={() => void refetch()}
        />
      </section>
    )
  }
  if (!data?.available) return null
  const format = new Intl.NumberFormat(i18n.language, {
    maximumFractionDigits: 1,
  })

  return (
    <section className="rounded-lg border border-border p-4">
      <h3 className="text-sm font-medium">{t('title')}</h3>
      <ul className="mt-3 grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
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
    </section>
  )
}

// ref: e9e1770995f4

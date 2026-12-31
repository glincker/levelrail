import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { NativeSelect } from '@/components/ui/native-select'
import { Skeleton } from '@/components/ui/skeleton'
import { useQueueHistory } from '../../queries/appQueues'

// Recharts stays out of the services chunk until a queue is opened.
const QueueHistoryChart = lazy(() => import('./QueueHistoryChart'))

const WINDOWS = ['1h', '6h', '24h', '168h'] as const

export function QueueHistory({
  app,
  database,
  prefix,
  queue,
}: Readonly<{
  app: string
  database: string
  prefix: string
  queue: string
}>) {
  const { t } = useTranslation('appQueues')
  const [span, setSpan] = useState<string>('24h')
  const { data, error } = useQueueHistory(app, database, prefix, queue, span)
  return (
    <section aria-label={t('history.title')} className="space-y-2 py-2">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h4 className="text-xs font-semibold">{t('history.title')}</h4>
        <NativeSelect
          aria-label={t('history.window')}
          value={span}
          onChange={(e) => {
            setSpan(e.target.value)
          }}
        >
          {WINDOWS.map((w) => (
            <option key={w} value={w}>
              {t(`history.windows.${w}`)}
            </option>
          ))}
        </NativeSelect>
      </div>
      {error ? (
        <p role="alert" className="text-xs wrap-anywhere text-muted-foreground">
          {error.message}
        </p>
      ) : !data ? (
        <Skeleton className="h-40 w-full" />
      ) : data.points.length === 0 ? (
        <p className="text-xs text-muted-foreground">{t('history.empty')}</p>
      ) : (
        <Suspense fallback={<Skeleton className="h-40 w-full" />}>
          <QueueHistoryChart points={data.points} />
        </Suspense>
      )}
    </section>
  )
}

// ref: 75f20ca40016

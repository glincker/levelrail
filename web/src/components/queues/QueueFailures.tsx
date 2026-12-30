import { useTranslation } from 'react-i18next'
import { SkeletonLine } from '@/components/kit'
import { LoadError } from '../LoadError'
import { formatDateTime } from '../../lib/formatDate'
import { useQueueFailures } from '../../queries/appQueues'
import { QueueRetryButton } from './QueueRetryButton'
import { stateKey } from './stateKey'

export function QueueFailures({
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
  const query = useQueueFailures(app, database, prefix, queue)
  const data = query.data
  if (query.isError)
    return (
      <LoadError error={query.error} onRetry={() => void query.refetch()} />
    )
  if (!data) return <SkeletonLine />

  const note =
    data.state !== 'ok'
      ? t(`state.${stateKey(data.state)}`)
      : data.details_hidden
        ? t('failures.hidden')
        : data.jobs.length === 0
          ? t('failures.none')
          : null
  if (note) return <p className="text-xs text-muted-foreground">{note}</p>

  return (
    <ul aria-label={t('failures.title', { queue })} className="space-y-2">
      {data.jobs.map((job) => (
        <li key={job.id} className="text-xs">
          <p className="font-mono font-medium wrap-anywhere">
            {job.name ?? job.id}
          </p>
          <p className="wrap-anywhere">
            {job.reason ?? t('failures.noReason')}
          </p>
          <p className="text-muted-foreground">
            {t('failures.meta', {
              attempts: job.attempts ?? t('unknown'),
              when: job.failed_at
                ? formatDateTime(new Date(job.failed_at))
                : t('unknown'),
            })}
          </p>
          <QueueRetryButton
            target={{ app, database, queue, prefix, jobId: job.id }}
            label={t('retry.one')}
            name={t('retry.oneNamed', { id: job.id })}
          />
        </li>
      ))}
    </ul>
  )
}

// ref: aded0e74946d

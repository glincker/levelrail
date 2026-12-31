import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { formatWait } from '../../lib/formatWait'
import type { AppQueue } from '../../types/appQueues'
import { QueueActions } from './QueueActions'
import { QueueFailures } from './QueueFailures'
import { QueueHistory } from './QueueHistory'
import { QueueRetryButton } from './QueueRetryButton'
import { queueRef } from './queueRef'

const COUNTS = [
  'waiting',
  'active',
  'delayed',
  'failed',
  'waiting_children',
  'kept_completed',
  'workers',
] as const

const STATUSES = [
  'paused',
  'no_worker',
  'not_processing',
  'has_failures',
] as const

export function QueueRow({
  app,
  database,
  queue,
}: Readonly<{ app: string; database: string; queue: AppQueue }>) {
  const { t } = useTranslation('appQueues')
  const [open, setOpen] = useState(false)
  const panel = useId()
  const oldest = queue.oldest_waiting_seconds
  const status = STATUSES.find((s) => s === queue.status)
  return (
    <li className="space-y-1 py-2">
      <button
        type="button"
        aria-expanded={open}
        aria-controls={panel}
        className="w-full rounded-md text-left focus-visible:outline-2 focus-visible:outline-ring"
        onClick={() => {
          setOpen(!open)
        }}
      >
        <span className="block font-mono text-sm font-medium wrap-anywhere">
          {queue.name}
        </span>
        <span className="flex flex-wrap gap-x-3 text-xs text-muted-foreground">
          {COUNTS.map((k) => (
            <span key={k}>
              {t(`count.${k}`, { value: queue[k] ?? t('unknown') })}
            </span>
          ))}
          <span>
            {t('count.oldest', {
              value:
                oldest === null ? t('unknown') : formatWait(Math.round(oldest)),
            })}
          </span>
          {queue.paused === null ? <span>{t('pausedUnknown')}</span> : null}
        </span>
      </button>
      {queue.status === 'has_failures' ? (
        <p className="text-xs text-muted-foreground">
          {queue.failed === null
            ? t('status.has_failures')
            : t('failedKept', { count: queue.failed })}
        </p>
      ) : queue.status ? (
        <p className="flex items-center gap-1 text-xs font-medium">
          <TriangleAlertGlassIcon
            aria-hidden="true"
            size="1.3em"
            className="text-tone-warning"
          />
          {status ? t(`status.${status}`) : queue.status}
        </p>
      ) : null}
      {queue.failed !== null && queue.failed > 0 ? (
        <QueueRetryButton
          target={{ app, database, queue: queue.name, prefix: queue.prefix }}
          label={t('retry.all')}
          name={t('retry.allNamed', { queue: queue.name })}
        />
      ) : null}
      <QueueActions
        appName={app}
        queue={queue.name}
        queueRef={queueRef(database, queue.prefix, queue.name)}
      />
      <div id={panel}>
        {open ? (
          <>
            <QueueHistory
              app={app}
              database={database}
              prefix={queue.prefix}
              queue={queue.name}
            />
            <QueueFailures
              app={app}
              database={database}
              prefix={queue.prefix}
              queue={queue.name}
            />
          </>
        ) : null}
      </div>
    </li>
  )
}

// ref: 824376794dce

import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { QueueWorkerGlassIcon } from '@thesvg/ui-react'
import { useFleetQueues } from '@/queries/appQueues'
import { Badge } from '@/components/ui/badge'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { FanOutPage } from './FanOutPage'

export function QueuesPage() {
  const { t } = useTranslation('queuesPage')
  const { apps, rows, unreadable, state } = useFleetQueues()
  const num = (n: number | null) => n ?? t('unknown')
  return (
    <FanOutPage
      title={t('title')}
      description={t('description')}
      apps={apps}
      state={state}
      checking={t('checking', { count: state.pending })}
      failedText={t('failedApps', { count: state.failed })}
      retryText={t('retry')}
      empty={rows.length === 0 && unreadable === 0}
      emptyIcon={<QueueWorkerGlassIcon className="size-6" />}
      emptyTitle={t('emptyTitle')}
      emptyDescription={t('emptyDescription')}
    >
      {unreadable > 0 ? (
        <p className="text-sm text-muted-foreground">
          {t('unreadable', { count: unreadable })}
        </p>
      ) : null}
      <ul className="space-y-2">
        {rows.map((r) => (
          <li
            key={`${r.app}/${r.database}/${r.queue.prefix}/${r.queue.name}`}
            className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-border px-3 py-2"
          >
            <TruncatedText
              as={Link}
              text={`${r.app} / ${r.queue.name}`}
              className="font-medium hover:underline"
              tagProps={{ to: '/apps/$name/services', params: { name: r.app } }}
            />
            <span className="flex flex-wrap items-center gap-2 text-sm">
              <span className="text-muted-foreground">{r.database}</span>
              <Badge variant={r.failed ? 'destructive' : 'outline'}>
                {t('failed', { value: num(r.failed) })}
              </Badge>
              <Badge variant="outline">
                {t('depth', { value: num(r.depth) })}
              </Badge>
            </span>
          </li>
        ))}
      </ul>
    </FanOutPage>
  )
}

// ref: 0bd7906358aa

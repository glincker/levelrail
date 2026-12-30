import { useTranslation } from 'react-i18next'
import { LayersGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { LoadError } from '../LoadError'
import { useAppProcesses } from '../../queries/appProcesses'
import { useAppQueues } from '../../queries/appQueues'
import type { QueueDatabase } from '../../types/appQueues'
import { PROCESSES_ID } from './processesId'
import { QueueRow } from './QueueRow'
import { stateKey } from './stateKey'

const hasNews = (d: QueueDatabase) => d.state !== 'ok' || d.queues.length > 0

function AddWorker({ app }: Readonly<{ app: string }>) {
  const { t } = useTranslation('appQueues')
  const processes = useAppProcesses(app).data?.processes
  if (!processes) return null
  if (!processes.some((p) => p.name !== 'web'))
    return <p className="text-xs text-muted-foreground">{t('declare')}</p>
  return (
    <Button
      type="button"
      size="sm"
      variant="outline"
      onClick={() => {
        const form = document.getElementById(PROCESSES_ID)
        form?.scrollIntoView({ block: 'nearest' })
        form?.focus()
      }}
    >
      {t('addWorker')}
    </Button>
  )
}

/** Job queues of the app's linked Redis; renders nothing when there is nothing to say. */
export function AppQueuesCard({ appName }: Readonly<{ appName: string }>) {
  const { t } = useTranslation('appQueues')
  const { data, isError, error, refetch } = useAppQueues(appName)
  // Without a queue anywhere, a database state alone is only noise.
  const found = (data ?? []).some((d) => d.queues.length > 0)
  const shown = found ? (data ?? []).filter(hasNews) : []
  if (!found && !(isError && !data)) return null
  const starved = shown.some((d) =>
    d.queues.some(
      (q) => q.status === 'no_worker' || q.status === 'not_processing',
    ),
  )
  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <LayersGlassIcon className="size-5" aria-hidden />
          {t('title')}
        </CardTitle>
      </CardHeader>
      <CardContent className="space-y-3">
        {isError ? (
          <LoadError error={error} onRetry={() => void refetch()} />
        ) : null}
        {shown.map((d) => (
          <section key={d.name} aria-label={d.name}>
            <h3 className="text-sm font-medium wrap-anywhere">{d.name}</h3>
            {d.state !== 'ok' ? (
              <p className="text-xs">{t(`state.${stateKey(d.state)}`)}</p>
            ) : null}
            <ul className="divide-y">
              {d.queues.map((q) => (
                <QueueRow
                  key={`${q.prefix}:${q.name}`}
                  app={appName}
                  database={d.name}
                  queue={q}
                />
              ))}
            </ul>
          </section>
        ))}
        {starved ? <AddWorker app={appName} /> : null}
      </CardContent>
    </Card>
  )
}

// ref: c96c77601bfd

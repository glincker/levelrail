import { useTranslation } from 'react-i18next'
import { ServerGlassIcon } from '@thesvg/ui-react'
import { EmptyState } from '@/components/ui/empty-state'
import { Progress } from '@/components/ui/progress'
import { SkeletonList, StatusPill } from '@/components/kit'
import { formatDurationMs } from '../../lib/deployDuration'
import { runnerTone } from '../../lib/hubView'
import {
  useHubQueue,
  type HubQueueItem,
  type HubRunner,
} from '../../queries/hubQueue'
import { HubError } from './HubError'
import { HubLogsLink } from './HubLogsLink'
import { TruncatedText } from '@/components/ui/TruncatedText'

export function RunnerCard({
  runner,
  work,
}: Readonly<{ runner: HubRunner; work: readonly HubQueueItem[] }>) {
  const { t } = useTranslation('hub')
  const slots = t('nodes.slots', {
    used: runner.slots_used,
    total: runner.slots_total,
  })
  return (
    <li
      data-testid="hub-runner"
      className="flex flex-col gap-2 rounded-xl border border-border bg-card p-3"
    >
      <span className="flex items-center justify-between gap-2">
        <TruncatedText
          as="span"
          text={runner.name}
          className="truncate text-sm font-medium"
        />
        <StatusPill
          size="sm"
          tone={runnerTone(runner.status)}
          live={runner.status === 'busy'}
          label={t(`runners.status.${runner.status}`, {
            defaultValue: runner.status,
          })}
        />
      </span>
      {runner.slots_total > 0 ? (
        <Progress
          value={Math.min(100, (runner.slots_used / runner.slots_total) * 100)}
          aria-label={slots}
        />
      ) : null}
      <span className="flex flex-wrap gap-x-3 text-xs text-muted-foreground">
        <span>{slots}</span>
        <span>{t('nodes.waiting', { count: runner.builds_waiting })}</span>
        <span>{t('runners.jobs', { count: runner.pipeline_jobs })}</span>
        <span>{t('runners.pressure', { level: runner.pressure })}</span>
      </span>
      {work.length > 0 ? (
        <ul
          aria-label={t('runners.work', { name: runner.name })}
          className="divide-y divide-border border-t border-border text-xs"
        >
          {work.map((w) => (
            <li
              key={`${w.kind}:${w.id}`}
              className="flex items-center gap-2 pt-1.5 pb-1 last:pb-0"
            >
              <TruncatedText
                as="span"
                text={w.app}
                className="truncate font-medium"
              />
              <span className="text-muted-foreground">
                {t(`queue.type.${w.kind}`)}
              </span>
              <span className="ml-auto text-muted-foreground tabular-nums">
                {formatDurationMs(w.age_seconds * 1000)}
              </span>
              <HubLogsLink
                app={w.app}
                deployId={w.deploy_id}
                runId={w.run_id}
              />
            </li>
          ))}
        </ul>
      ) : null}
    </li>
  )
}

export function HubRunnersView() {
  const { t } = useTranslation('hub')
  const query = useHubQueue({})
  if (query.isPending) return <SkeletonList rows={3} />
  if (query.isError) {
    return (
      <HubError
        message={query.error.message}
        onRetry={() => {
          void query.refetch()
        }}
      />
    )
  }
  if (query.data.runners.length === 0) {
    return (
      <EmptyState
        icon={<ServerGlassIcon size="1.4em" />}
        title={t('nodes.none')}
      />
    )
  }
  return (
    <ul
      aria-label={t('views.runners')}
      className="grid gap-2 sm:grid-cols-2 xl:grid-cols-3"
    >
      {query.data.runners.map((r) => (
        <RunnerCard
          key={r.id || r.kind}
          runner={r}
          work={query.data.items.filter(
            (i) => i.state === 'running' && i.runner === r.name,
          )}
        />
      ))}
    </ul>
  )
}

// ref: 2aee15105b60

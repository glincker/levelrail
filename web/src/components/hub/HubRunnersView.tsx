import { useTranslation } from 'react-i18next'
import { ServerGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { EmptyState } from '@/components/ui/empty-state'
import { Progress } from '@/components/ui/progress'
import { SkeletonList } from '@/components/kit'
import { useHubQueue, type HubRunner } from '../../queries/hubQueue'
import { HubError } from './HubError'

function RunnerCard({ runner }: Readonly<{ runner: HubRunner }>) {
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
        <span className="truncate text-sm font-medium">{runner.name}</span>
        <Badge variant="outline">
          {t(`runners.status.${runner.status}`, {
            defaultValue: runner.status,
          })}
        </Badge>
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
        <RunnerCard key={r.id || r.kind} runner={r} />
      ))}
    </ul>
  )
}

// ref: 2aee15105b60

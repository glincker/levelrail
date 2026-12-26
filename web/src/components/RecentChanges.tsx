import { useMemo } from 'react'
import { InfoTip, Timeline } from '@/components/kit'
import { useAppChanges } from '../queries/appChanges'
import { LoadError } from './LoadError'
import { toTimelineItems } from './recentChangesItems'

// What changed on an app in the window before `until` (empty means now).
export function RecentChanges({
  app,
  until = '',
  className,
}: {
  app: string
  until?: string
  className?: string
}) {
  const { data, isLoading, isError, error, refetch } = useAppChanges(app, until)
  const items = useMemo(() => toTimelineItems(data?.changes ?? []), [data])
  if (isError && !data)
    return (
      <div className={className}>
        <LoadError
          title="Recent changes"
          error={error}
          onRetry={() => void refetch()}
        />
      </div>
    )
  if (!isLoading && data === null) return null

  const minutes = data ? Math.round(data.window_seconds / 60) : 30
  const more = data ? data.total - data.changes.length : 0
  return (
    <div className={className} data-testid="recent-changes">
      <h3 className="mb-2 flex items-center gap-1 text-xs font-semibold text-foreground">
        What changed in the last {minutes} minutes
        <InfoTip label="About recent changes">
          Deploys (with digest and who), rollbacks, config, domain, scaling and
          load balancer changes, and env or secret key names. Values are never
          shown.
        </InfoTip>
      </h3>
      <Timeline
        items={items}
        loading={isLoading}
        emptyLabel="Nothing changed on this app in that window."
      />
      {more > 0 ? (
        <p className="mt-2 text-xs text-muted-foreground">and {more} more</p>
      ) : null}
    </div>
  )
}

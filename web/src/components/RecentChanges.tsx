import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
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
  const { t } = useTranslation('recentChanges')
  const { data, isLoading, isError, error, refetch } = useAppChanges(app, until)
  const items = useMemo(() => toTimelineItems(data?.changes ?? []), [data])
  if (isError && !data)
    return (
      <div className={className}>
        <LoadError
          title={t('title')}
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
        {t('window', { count: minutes })}
        <InfoTip label={t('about')}>{t('aboutBody')}</InfoTip>
      </h3>
      <Timeline items={items} loading={isLoading} emptyLabel={t('empty')} />
      {more > 0 ? (
        <p className="mt-2 text-xs text-muted-foreground">
          {t('more', { count: more })}
        </p>
      ) : null}
    </div>
  )
}

import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import {
  CircleCheckGlassIcon,
  CircleQuestionMarkGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { InfoTip, Timeline } from '@/components/kit'
import { useAppChanges } from '../queries/appChanges'
import { useChangeGuard } from '../queries/changeGuard'
import { LoadError } from './LoadError'
import { toTimelineItems } from './recentChangesItems'

const VERDICTS = {
  ok: { Icon: CircleCheckGlassIcon, tone: 'text-success' },
  suspect: { Icon: TriangleAlertGlassIcon, tone: 'text-destructive' },
  cannot_tell: {
    Icon: CircleQuestionMarkGlassIcon,
    tone: 'text-muted-foreground',
  },
} as const

// Whether the last config change broke the app. Hidden until one is recorded.
function ChangeVerdict({ app }: { app: string }) {
  const { t } = useTranslation('recentChanges')
  const { data } = useChangeGuard(app)
  if (!data?.revision) return null
  const { Icon, tone } = VERDICTS[data.verdict]
  return (
    <div
      role="status"
      className="mb-2 flex items-start gap-2 text-xs"
      data-testid="change-guard"
    >
      <Icon size="1.4em" className={tone} aria-hidden />
      <p>
        <span className={`font-semibold ${tone}`}>
          {t(`guard.${data.verdict}`, { revision: data.revision })}
        </span>{' '}
        <span className="text-muted-foreground">
          {data.message}
          {data.final ? null : ` ${t('guard.notFinal')}`}
        </span>
      </p>
    </div>
  )
}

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
      {until === '' && data ? <ChangeVerdict app={app} /> : null}
      <Timeline items={items} loading={isLoading} emptyLabel={t('empty')} />
      {more > 0 ? (
        <p className="mt-2 text-xs text-muted-foreground">
          {t('more', { count: more })}
        </p>
      ) : null}
    </div>
  )
}

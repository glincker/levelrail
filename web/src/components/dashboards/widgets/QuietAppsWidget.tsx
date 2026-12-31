import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { formatDateTime } from '@/lib/formatDate'
import { useQuietApps } from '@/queries/quietApps'
import { Muted, WidgetSkeleton } from './parts'

const MAX_ROWS = 6

/** Apps with no deploy and no traffic lately; unknown traffic is labelled, never called quiet. */
export function QuietAppsWidget() {
  const { t } = useTranslation('dashboards')
  const q = useQuietApps()
  if (q.isLoading) return <WidgetSkeleton />
  if (q.error || !q.data) return <Muted>{t('fleet.loadFailed')}</Muted>
  const { apps, days } = q.data
  if (apps.length === 0) {
    return <Muted>{t('fleet.quiet.empty', { count: days })}</Muted>
  }
  return (
    <div className="space-y-2">
      <ul className="space-y-1 text-sm">
        {apps.slice(0, MAX_ROWS).map((a) => (
          <li key={a.name}>
            <Link
              to="/apps/$name/overview"
              params={{ name: a.name }}
              className="flex justify-between gap-3 rounded-sm hover:underline focus-visible:ring-2 focus-visible:ring-ring/60 focus-visible:outline-none"
            >
              <TruncatedText as="span" text={a.name} />
              <span className="shrink-0 text-xs text-muted-foreground">
                {a.status === 'unknown'
                  ? t('fleet.quiet.unknown')
                  : a.last_deploy_at
                    ? formatDateTime(new Date(a.last_deploy_at), {
                        dateStyle: 'medium',
                      })
                    : t('fleet.quiet.never')}
              </span>
            </Link>
          </li>
        ))}
      </ul>
      {apps.length > MAX_ROWS ? (
        <p className="text-xs text-muted-foreground">
          {t('fleet.quiet.more', { count: apps.length - MAX_ROWS })}
        </p>
      ) : null}
    </div>
  )
}

import { LoadError } from '@/components/LoadError'
import { Link } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { BellGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { EmptyState } from '@/components/ui/empty-state'
import { Skeleton } from '@/components/ui/skeleton'
import { formatDate } from '@/lib/format'
import { ANNOUNCEMENT_SETTING_KEYS } from '@/queries/announcementKeys'
import { announcementsQueryOptions } from '@/queries/announcements'
import { useRuntimeSettings } from '@/queries/runtimeSettings'
import { AnnouncementModeControl } from './AnnouncementModeControl'

const LATEST = 2

/** AnnouncementsPanel shows the newest notices beside the one setting that decides what is fetched. */
export function AnnouncementsPanel() {
  const { t } = useTranslation('announcements')
  const feed = useQuery(announcementsQueryOptions())
  const settings = useRuntimeSettings(ANNOUNCEMENT_SETTING_KEYS)
  if (feed.isPending) {
    return <Skeleton className="h-20 w-full" aria-hidden="true" />
  }
  if (feed.isError) {
    return <LoadError error={feed.error} onRetry={() => void feed.refetch()} />
  }

  const { status } = feed.data
  const off = status.mode === 'off'
  // The newsletter is a quiet list that stays on its own page.
  const latest = (feed.data.items ?? [])
    .filter((a) => a.tier !== 'newsletter' && !a.dismissed)
    .sort((a, b) => Date.parse(b.issued_at) - Date.parse(a.issued_at))
    .slice(0, LATEST)
  const problem = off
    ? null
    : status.last_error
      ? t(`page.fetchError.${status.last_error}`, {
          defaultValue: t('page.fetchError.fetch_failed'),
        })
      : !status.trust_configured
        ? t('page.noTrust')
        : status.stale
          ? t('page.stale')
          : null

  return (
    <div className="@container">
      <div className="grid items-start gap-4 @2xl:grid-cols-[minmax(0,1fr)_20rem]">
        <div className="min-w-0 space-y-2">
          {latest.length > 0 ? (
            <ul aria-label={t('page.notices')} className="space-y-2.5">
              {latest.map((a) => (
                <li key={a.id} className="flex flex-wrap items-center gap-2">
                  <Badge
                    variant={a.tier === 'critical' ? 'destructive' : 'outline'}
                  >
                    {t(`tier.${a.tier}`, { defaultValue: t('tier.info') })}
                  </Badge>
                  <Link
                    to="/settings/announcements"
                    className="min-w-0 flex-1 basis-40 rounded-sm text-sm font-medium break-words outline-none hover:underline focus-visible:ring-2 focus-visible:ring-ring"
                  >
                    {a.title}
                  </Link>
                  <span className="text-xs text-muted-foreground">
                    {formatDate(a.issued_at, '')}
                  </span>
                </li>
              ))}
            </ul>
          ) : (
            <EmptyState
              compact
              icon={<BellGlassIcon className="size-5" />}
              title={off ? t('page.emptyOffTitle') : t('page.emptyTitle')}
              description={off ? undefined : t('page.emptyBody')}
            />
          )}
          {problem ? (
            <p role="status" className="text-xs text-tone-warning">
              {problem}
            </p>
          ) : null}
        </div>
        {/* Reading the settings can need more rights than reading the feed. */}
        {settings.data ? (
          <div className="min-w-0 space-y-1.5">
            <p className="text-xs text-muted-foreground">{t('card.mode')}</p>
            <AnnouncementModeControl settings={settings.data.settings} />
          </div>
        ) : null}
      </div>
    </div>
  )
}

// ref: 3636aa63eb52

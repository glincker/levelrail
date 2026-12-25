import { useTranslation } from 'react-i18next'
import { StatusBadge } from '@/components/ui/status-badge'
import type {
  AppTrackingLink,
  TrackingRelease,
} from '../../types/trackingServers'
import { RelativeTime } from '../kit'

/** ReleaseLine says whether a deploy was recorded and how many errors are new since. */
export function ReleaseLine({
  link,
  release,
}: {
  link: AppTrackingLink
  release: TrackingRelease
}) {
  const { t } = useTranslation('errorTracking')
  if (release.status === 'failed') {
    return (
      <p className="text-xs break-words text-tone-danger">
        {t('release.failed', { error: release.error ?? '' })}
      </p>
    )
  }
  const count = release.new_errors
  return (
    <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
      <span>
        {t('release.recorded')} <RelativeTime at={release.finished_at} />
      </span>
      {count === undefined ? null : (
        <StatusBadge
          tone={count > 0 ? 'danger' : 'success'}
          label={t('release.newErrors', { n: count })}
        />
      )}
      {count !== undefined && count > 0 && link.project_url ? (
        <a
          href={link.project_url}
          target="_blank"
          rel="noreferrer noopener"
          className="text-primary underline underline-offset-4"
        >
          {t('release.open')}
        </a>
      ) : null}
    </div>
  )
}

// ref: 3f97fdd56a58

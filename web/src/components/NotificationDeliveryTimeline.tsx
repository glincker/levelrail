import { useTranslation } from 'react-i18next'
import { formatAbsoluteTime, formatRelativeTime } from '@/lib/relativeTime'
import type { NotificationDelivery } from '../types/notificationChannel'

// Last attempts shown as dots so a failing channel stands out at a glance.
export const TIMELINE_ATTEMPTS = 20

export function NotificationDeliveryTimeline({
  deliveries,
}: {
  deliveries: NotificationDelivery[]
}) {
  const { t } = useTranslation('settings')
  const recent = deliveries.slice(0, TIMELINE_ATTEMPTS).reverse()
  if (recent.length === 0) return null
  return (
    <ol
      className="flex flex-wrap items-center gap-1"
      aria-label={t('channelsPage.timeline.label')}
    >
      {recent.map((d) => (
        <li
          key={d.id}
          data-outcome={d.success ? 'ok' : 'failed'}
          title={`${formatAbsoluteTime(d.created_at)} (${formatRelativeTime(d.created_at)})${d.success ? '' : `: ${d.error ?? t('channelsPage.timeline.failed')}`}`}
          className={
            d.success
              ? 'size-3 rounded-full bg-success'
              : 'size-3 rounded-full bg-destructive'
          }
        >
          <span className="sr-only">
            {d.success
              ? t('channelsPage.timeline.delivered')
              : t('channelsPage.timeline.failed')}
          </span>
        </li>
      ))}
    </ol>
  )
}

// ref: d2604430546c

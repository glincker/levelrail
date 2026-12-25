import { useTranslation } from 'react-i18next'
import { formatAbsoluteTime, formatRelativeTime } from '@/lib/relativeTime'
import {
  deliveryOutcome,
  heldReason,
  type NotificationDelivery,
} from '../types/notificationChannel'

// Last attempts shown as dots so a failing channel stands out at a glance.
export const TIMELINE_ATTEMPTS = 20

const DOT_CLASS = {
  ok: 'bg-success',
  held: 'bg-muted-foreground',
  failed: 'bg-destructive',
}

export function NotificationDeliveryTimeline({
  deliveries,
}: {
  deliveries: NotificationDelivery[]
}) {
  const { t } = useTranslation(['settings', 'alertSetup'])
  const recent = deliveries.slice(0, TIMELINE_ATTEMPTS).reverse()
  if (recent.length === 0) return null
  return (
    <ol
      className="flex flex-wrap items-center gap-1"
      aria-label={t('channelsPage.timeline.label')}
    >
      {recent.map((d) => {
        const outcome = deliveryOutcome(d)
        const label =
          outcome === 'held'
            ? t('alertSetup:held.label')
            : outcome === 'ok'
              ? t('channelsPage.timeline.delivered')
              : t('channelsPage.timeline.failed')
        const detail =
          outcome === 'held'
            ? `: ${t(`alertSetup:held.reason.${heldReason(d.error)}`)}`
            : outcome === 'failed'
              ? `: ${d.error ?? label}`
              : ''
        return (
          <li
            key={d.id}
            data-outcome={outcome}
            title={`${formatAbsoluteTime(d.created_at)} (${formatRelativeTime(d.created_at)})${detail}`}
            className={`size-3 rounded-full ${DOT_CLASS[outcome]}`}
          >
            <span className="sr-only">{label}</span>
          </li>
        )
      })}
    </ol>
  )
}

// ref: d2604430546c

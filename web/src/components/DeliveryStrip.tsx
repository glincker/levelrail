import { useTranslation } from 'react-i18next'
import { formatDateTime } from '@/lib/formatDate'
import { cn } from '@/lib/utils'
import type { WebhookDelivery } from '../types/webhookDelivery'

// Failed marks are tall and succeeded ones short, so colour is not the only cue.
export function DeliveryStrip({
  deliveries,
  isFailed,
}: {
  deliveries: readonly WebhookDelivery[]
  isFailed: (d: WebhookDelivery) => boolean
}) {
  const { t } = useTranslation('gitSource')
  if (deliveries.length === 0) return null
  const ordered = [...deliveries].sort(
    (a, b) => Date.parse(a.received_at) - Date.parse(b.received_at),
  )
  return (
    <figure className="space-y-1">
      <ul
        className="flex flex-wrap items-end gap-0.5"
        aria-label={t('deliveries.stripLabel')}
      >
        {ordered.map((d) => {
          const failed = isFailed(d)
          const label = t(
            failed ? 'deliveries.stripFailed' : 'deliveries.stripOk',
            { time: formatDateTime(new Date(d.received_at)) },
          )
          return (
            <li
              key={d.id}
              title={label}
              className={cn(
                'w-1.5 rounded-sm',
                failed ? 'h-4 bg-destructive' : 'h-2 bg-success',
              )}
            >
              <span className="sr-only">{label}</span>
            </li>
          )
        })}
      </ul>
      <figcaption className="text-xs text-muted-foreground">
        {t('deliveries.stripSummary', {
          failed: ordered.filter(isFailed).length,
          total: ordered.length,
        })}
      </figcaption>
    </figure>
  )
}

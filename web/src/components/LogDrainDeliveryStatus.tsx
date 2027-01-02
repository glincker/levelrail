import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { CopyButton } from '@/components/ui/copy-button'
import { formatDateTime } from '../lib/formatDate'
import { redactSecrets } from '../lib/deployReport'
import { useLogDrainDelivery } from '../queries/logDrainDelivery'

const VARIANT = {
  ok: 'success',
  failing: 'destructive',
  no_data: 'muted',
} as const

/** Says whether log lines are reaching the drain, why not, and what was lost. */
export function LogDrainDeliveryStatus({
  appName,
  onEdit,
}: Readonly<{ appName: string; onEdit: () => void }>) {
  const { t } = useTranslation('integrations')
  const delivery = useLogDrainDelivery(appName, true).data
  if (!delivery?.state) return null
  const lost = delivery.dropped_lines ?? 0
  return (
    <div className="space-y-2 text-sm">
      <div className="flex flex-wrap items-center gap-2">
        <Badge variant={VARIANT[delivery.state]}>
          {t(`logDrain.state.${delivery.state}`)}
        </Badge>
        {delivery.last_success_at ? (
          <span className="text-xs text-muted-foreground">
            {t('logDrain.lastSuccess', {
              when: formatDateTime(delivery.last_success_at),
            })}
          </span>
        ) : null}
        {lost > 0 ? (
          <span className="text-xs text-tone-warning">
            {t('logDrain.linesLost', { count: lost })}
          </span>
        ) : null}
      </div>
      {delivery.state === 'failing' ? (
        <div className="space-y-2 rounded-xl border border-tone-danger-border bg-tone-danger-soft p-3">
          {delivery.last_error ? (
            <p className="break-words text-tone-danger">
              {redactSecrets(delivery.last_error)}
            </p>
          ) : null}
          {delivery.fix ? (
            <div className="flex items-center gap-2">
              <code className="min-w-0 break-all text-xs">{delivery.fix}</code>
              <CopyButton value={delivery.fix} />
            </div>
          ) : null}
          <Button type="button" size="sm" variant="outline" onClick={onEdit}>
            {t('logDrain.editSettings')}
          </Button>
        </div>
      ) : null}
    </div>
  )
}

// ref: 4efc01c61919

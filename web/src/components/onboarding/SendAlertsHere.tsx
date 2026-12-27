import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { useAlertRoutes, useSaveAlertRoute } from '../../queries/alertRoutes'
import type { NotificationChannel } from '../../types/notificationChannel'

/** SendAlertsHere makes a channel the default route, so alerts with no other route reach it. */
export function SendAlertsHere({ channel }: { channel: NotificationChannel }) {
  const { t } = useTranslation('onboarding')
  const routes = useAlertRoutes()
  const save = useSaveAlertRoute()

  // A channel limited to one project cannot serve the default route.
  if (!routes.data || channel.project_id) return null
  const existing = routes.data.find((r) => r.default)
  if (existing) {
    return existing.channel_id === channel.id ? (
      <p role="status" className="text-sm text-tone-success wrap-anywhere">
        {t('notifications.sendingAllHere', { name: channel.name })}
      </p>
    ) : null
  }

  return (
    <div className="flex flex-wrap items-center gap-2">
      <Button
        type="button"
        size="sm"
        variant="outline"
        className="h-auto max-w-full py-1 whitespace-normal wrap-anywhere"
        disabled={save.isPending}
        onClick={() =>
          save.mutate({
            body: {
              name: channel.name,
              position: 0,
              enabled: true,
              default: true,
              continue: false,
              app: '',
              project_id: '',
              team_id: '',
              severity: '',
              kind: '',
              channel_id: channel.id,
            },
          })
        }
      >
        {t('notifications.sendAll', { name: channel.name })}
      </Button>
      {save.isError ? (
        <span role="alert" className="text-sm text-destructive wrap-anywhere">
          {save.error.message}
        </span>
      ) : null}
    </div>
  )
}

// ref: 0c5132ff9ef3

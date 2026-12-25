import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import {
  useCancelScheduledDeploy,
  useScheduledDeploys,
} from '../../queries/scheduledDeploys'
import { formatDateTime } from '@/lib/formatDate'

// Promotions waiting to run onto targetApp, with cancel. Renders nothing when there are none.
export function ScheduledPromotions({
  targetApp,
  title,
  enabled,
}: {
  targetApp: string
  title: string
  enabled: boolean
}) {
  const { t } = useTranslation('smartDeploy')
  const list = useScheduledDeploys(targetApp, enabled)
  const cancel = useCancelScheduledDeploy(targetApp)
  const rows = (list.data ?? []).filter(
    (d) => d.kind === 'promote' && d.status === 'pending',
  )
  if (list.isError) {
    return (
      <p role="alert" className="text-xs text-destructive">
        {t('schedule.list.loadFailed')}
      </p>
    )
  }
  if (rows.length === 0) return null

  return (
    <section aria-label={title} className="space-y-1 text-sm">
      <p className="text-xs font-medium">{title}</p>
      <ul className="space-y-1">
        {rows.map((d) => (
          <li
            key={d.id}
            className="flex items-center justify-between gap-2 rounded-md border border-border p-2"
          >
            <div className="min-w-0">
              <p className="font-mono text-xs break-all">{d.image}</p>
              <p className="text-xs text-muted-foreground">
                {t('schedule.list.runsAt', {
                  when: formatDateTime(new Date(d.run_at)),
                })}
              </p>
            </div>
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={cancel.isPending}
              onClick={() => {
                cancel.mutate(d.id, {
                  onSuccess: () => {
                    toast.add({
                      title: t('schedule.toast.canceled'),
                      type: 'success',
                    })
                  },
                  onError: (e) => {
                    toast.add({
                      title: t('schedule.toast.cancelFailed'),
                      description: e.message,
                      type: 'error',
                    })
                  },
                })
              }}
            >
              {t('schedule.list.cancel')}
            </Button>
          </li>
        ))}
      </ul>
    </section>
  )
}

// ref: 201f6ea026c9

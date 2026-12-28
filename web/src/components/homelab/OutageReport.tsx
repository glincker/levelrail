import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { useLatestOutage, useRunMissed } from '../../queries/outages'

// The latest reboot, restart or uplink loss and what it left behind.
export function OutageReport() {
  const { t, i18n } = useTranslation('outages')
  const { data } = useLatestOutage()
  const run = useRunMissed()
  if (!data) return null

  const start = (path: string) =>
    run.mutate(path, {
      onSuccess: () => toast.add({ title: t('started'), type: 'success' }),
      onError: (err: Error) =>
        toast.add({
          title: t('failed'),
          description: err.message,
          type: 'error',
        }),
    })
  const nothing =
    !data.apps_not_back.length &&
    !data.missed_tasks.length &&
    !data.missed_backups.length

  return (
    <section className="space-y-3 rounded-lg border border-border p-4">
      <h3 className="text-sm font-medium">{t(`kind.${data.kind}`)}</h3>
      <p className="text-sm text-muted-foreground">
        {t('when', {
          from: new Date(data.started_at).toLocaleString(i18n.language),
          minutes: Math.round(data.duration_seconds / 60),
        })}
      </p>
      {nothing ? <p className="text-sm">{t('allBack')}</p> : null}
      <ul className="space-y-2 text-sm">
        {data.apps_not_back.map((app) => (
          <li key={app}>
            <a className="underline" href={`/apps/${encodeURIComponent(app)}`}>
              {t('notBack', { name: app })}
            </a>
          </li>
        ))}
        {data.missed_tasks.map((task) => (
          <li key={task.id} className="flex flex-wrap items-center gap-3">
            <span className="flex-1">
              {t('task', { app: task.app, schedule: task.schedule })}
            </span>
            <Button
              size="sm"
              variant="outline"
              disabled={run.isPending}
              onClick={() =>
                start(
                  `/api/v1/apps/${encodeURIComponent(task.app)}/scheduled-tasks/${encodeURIComponent(task.id)}/run`,
                )
              }
            >
              {t('run')}
            </Button>
          </li>
        ))}
        {data.missed_backups.map((b) => (
          <li key={b.database} className="flex flex-wrap items-center gap-3">
            <span className="flex-1">
              {t('backup', { name: b.database })}
            </span>
            <Button
              size="sm"
              variant="outline"
              disabled={run.isPending}
              onClick={() =>
                start(
                  `/api/v1/databases/${encodeURIComponent(b.database)}/backups`,
                )
              }
            >
              {t('run')}
            </Button>
          </li>
        ))}
      </ul>
    </section>
  )
}

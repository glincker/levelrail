import { formatDateTime } from '@/lib/formatDate'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { toast } from '@/components/ui/toast'
import { logsAround } from '../../lib/observabilitySearch'
import { useLatestOutage, useRunMissed } from '../../queries/outages'

// The latest reboot, restart or uplink loss and what it left behind.
export function OutageReport() {
  const { t } = useTranslation('outages')
  const { data } = useLatestOutage()
  const run = useRunMissed()
  const [preview, setPreview] = useState(false)
  if (!data) return null

  const taskPath = (app: string, id: string) =>
    `/api/v1/apps/${encodeURIComponent(app)}/scheduled-tasks/${encodeURIComponent(id)}/run`
  const backupPath = (database: string) =>
    `/api/v1/databases/${encodeURIComponent(database)}/backups`
  const restartPath = (app: string) =>
    `/api/v1/apps/${encodeURIComponent(app)}/restart`
  const missed = [
    ...data.apps_not_back.map((app) => ({
      label: t('restartApp', { name: app }),
      path: restartPath(app),
    })),
    ...data.missed_tasks.map((task) => ({
      label: t('task', { app: task.app, schedule: task.schedule }),
      path: taskPath(task.app, task.id),
    })),
    ...data.missed_backups.map((b) => ({
      label: t('backup', { name: b.database }),
      path: backupPath(b.database),
    })),
  ]
  // One at a time, and one failure does not stop the rest.
  const runAll = async () => {
    setPreview(false)
    let failed = 0
    for (const job of missed) {
      try {
        await run.mutateAsync(job.path)
      } catch {
        failed += 1
      }
    }
    toast.add(
      failed === 0
        ? { title: t('started'), type: 'success' }
        : { title: t('someFailed', { number: failed }), type: 'error' },
    )
  }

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
  // The same padding as other "logs around this moment" links, on both ends of the outage.
  const { from } = logsAround(data.started_at)
  const { to } = logsAround(data.ended_at)
  const logsLink = (app: string) =>
    from && to ? (
      <a
        className="underline"
        href={`/apps/${encodeURIComponent(app)}/logs?${new URLSearchParams({ tab: 'search', from, to }).toString()}`}
      >
        {t('logs', { name: app })}
      </a>
    ) : null
  const nothing =
    !data.apps_unknown &&
    !data.apps_not_back.length &&
    !data.missed_tasks.length &&
    !data.missed_backups.length

  return (
    <section className="space-y-3 rounded-lg border border-border p-4">
      <h3 className="text-sm font-medium">{t(`kind.${data.kind}`)}</h3>
      <p className="text-sm text-muted-foreground">
        {t('when', {
          from: formatDateTime(data.started_at),
          minutes: Math.round(data.duration_seconds / 60),
        })}
      </p>
      {nothing ? <p className="text-sm">{t('allBack')}</p> : null}
      {data.apps_unknown ? (
        <p role="alert" className="text-sm text-tone-warning">
          {t('appsUnknown')}
        </p>
      ) : null}
      <ul className="space-y-2 text-sm">
        {data.apps_not_back.map((app) => (
          <li key={app} className="flex flex-wrap items-center gap-3">
            <a className="underline" href={`/apps/${encodeURIComponent(app)}`}>
              {t('notBack', { name: app })}
            </a>
            {logsLink(app)}
            <Button
              size="sm"
              variant="outline"
              disabled={run.isPending}
              onClick={() => start(restartPath(app))}
            >
              {t('restart')}
            </Button>
          </li>
        ))}
        {data.missed_tasks.map((task) => (
          <li key={task.id} className="flex flex-wrap items-center gap-3">
            <span className="flex-1">
              {t('task', { app: task.app, schedule: task.schedule })}
            </span>
            {logsLink(task.app)}
            <Button
              size="sm"
              variant="outline"
              disabled={run.isPending}
              onClick={() => start(taskPath(task.app, task.id))}
            >
              {t('run')}
            </Button>
          </li>
        ))}
        {data.missed_backups.map((b) => (
          <li key={b.database} className="flex flex-wrap items-center gap-3">
            <span className="flex-1">{t('backup', { name: b.database })}</span>
            <Button
              size="sm"
              variant="outline"
              disabled={run.isPending}
              onClick={() => start(backupPath(b.database))}
            >
              {t('run')}
            </Button>
          </li>
        ))}
      </ul>
      {missed.length > 1 ? (
        <Button
          size="sm"
          disabled={run.isPending}
          onClick={() => setPreview(true)}
        >
          {t('runAll')}
        </Button>
      ) : null}
      {preview ? (
        <ModalShell
          open
          onOpenChange={setPreview}
          size="md"
          title={t('runAll')}
          subtitle={t('runAllHint', { number: missed.length })}
        >
          <ul className="space-y-1 text-sm">
            {missed.map((job) => (
              <li key={job.path}>{job.label}</li>
            ))}
          </ul>
          <ModalFooter>
            <Button type="button" onClick={() => void runAll()}>
              {t('runAll')}
            </Button>
          </ModalFooter>
        </ModalShell>
      ) : null}
    </section>
  )
}

// ref: ef82edc2d935

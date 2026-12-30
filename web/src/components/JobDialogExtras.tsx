import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { appCommandsQueryOptions } from '../queries/appCommands'
import { isValidTimeZone, nextRuns, parseCron } from '../lib/cronNext'
import { jobSchema, type JobFormValues } from '../lib/jobForm'
import type { ScheduledTask } from '../types/scheduledTasks'
import { RunScheduledTaskButton } from './RunScheduledTaskButton'

/** One click on a command the app already saved. */
export function SavedCommandChips({
  app,
  onPick,
}: {
  app: string
  onPick: (command: string) => void
}) {
  const { t } = useTranslation('jobs')
  const { data } = useQuery({
    ...appCommandsQueryOptions(app),
    retry: false,
  })
  // A command whose text is withheld from this user cannot be filled in.
  const usable = (Array.isArray(data) ? data : []).filter((c) => c.command)
  if (usable.length === 0) return null
  return (
    <div
      role="group"
      aria-label={t('dialog.savedCommands')}
      className="flex flex-wrap items-center gap-1.5"
    >
      <span className="text-xs text-muted-foreground">
        {t('dialog.savedCommands')}
      </span>
      {usable.map((c) => (
        <Button
          key={c.name}
          type="button"
          size="xs"
          variant="outline"
          aria-label={t('dialog.useSavedCommand', { name: c.name })}
          onClick={() => {
            onPick(c.command ?? '')
          }}
        >
          {c.name}
        </Button>
      ))}
    </div>
  )
}

/** One sentence on what saving will do; hidden while the form is invalid. */
export function JobOutcomeLine({
  app,
  values,
  cron,
  now,
}: {
  app: string
  values: JobFormValues
  cron: string
  now?: number
}) {
  const { t, i18n } = useTranslation('jobs')
  const [mountedAt] = useState(() => Date.now())
  if (!jobSchema.safeParse(values).success) return null
  const command =
    values.mode === 'http'
      ? `${values.httpMethod} ${values.httpPath}`
      : values.command.trim()
  const base = { app, command }
  const overlap = t(`whatHappens.overlap.${values.concurrencyPolicy}`)

  let text: string
  if (!values.enabled) {
    text = t('whatHappens.off', base)
  } else if (values.afterJob) {
    text = t('whatHappens.after', { ...base, job: values.afterJob, overlap })
  } else {
    const spec = parseCron(cron)
    const zone = values.timezone.trim() || 'UTC'
    if (!spec || !isValidTimeZone(zone)) return null
    const [next] = nextRuns(spec, zone, now ?? mountedAt, 1)
    if (next === undefined) return null
    const when = new Intl.DateTimeFormat(i18n.language, {
      timeZone: zone,
      dateStyle: 'medium',
      timeStyle: 'short',
    }).format(new Date(next))
    text = t('whatHappens.next', {
      ...base,
      when,
      zone,
      overlap,
      missed: t(`whatHappens.missed.${values.catchUp}`),
    })
  }
  return <p className="text-sm wrap-anywhere text-foreground">{text}</p>
}

/** What to do with a job just created: run it, watch it, or move on. */
export function JobCreatedNotice({
  app,
  task,
  onSeeRuns,
  onDismiss,
}: {
  app: string
  task: ScheduledTask
  onSeeRuns?: () => void
  onDismiss: () => void
}) {
  const { t } = useTranslation('jobs')
  return (
    <div
      role="group"
      aria-label={t('dialog.created')}
      className="flex flex-wrap items-center gap-2 rounded-lg border border-border bg-muted/40 px-3 py-2"
    >
      <p className="min-w-0 flex-1 text-sm wrap-anywhere">
        {t('created.title', { name: task.name || t('unnamed') })}
      </p>
      {/* Creating and running need the same access, so no separate check. */}
      <RunScheduledTaskButton appName={app} task={task} />
      {onSeeRuns ? (
        <Button type="button" size="sm" variant="outline" onClick={onSeeRuns}>
          {t('created.seeRuns')}
        </Button>
      ) : null}
      <Button type="button" size="sm" variant="ghost" onClick={onDismiss}>
        {t('created.dismiss')}
      </Button>
    </div>
  )
}

// ref: 595371097f39

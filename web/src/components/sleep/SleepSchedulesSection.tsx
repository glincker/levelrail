import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { useCanDeploy } from '../../hooks/useCanDeploy'
import {
  useSleepScheduleActions,
  useSleepSchedules,
  type SleepSchedule,
} from '../../queries/sleepSchedules'
const SleepScheduleEditor = lazy(() => import('./SleepScheduleEditor'))

function ScheduleRow({
  schedule,
  canDelete,
  onTemplate,
}: {
  schedule: SleepSchedule
  canDelete: boolean
  onTemplate: (s: SleepSchedule) => void
}) {
  const { t, i18n } = useTranslation('sleepSchedules')
  const { remove } = useSleepScheduleActions()
  const [confirming, setConfirming] = useState(false)
  const when = (iso: string) =>
    new Intl.DateTimeFormat(i18n.language, {
      dateStyle: 'medium',
      timeStyle: 'short',
    }).format(new Date(iso))
  const targets = [...(schedule.apps ?? []), ...(schedule.databases ?? [])]
  const details = [
    schedule.timezone,
    schedule.sleep_cron ? t('row.sleep', { cron: schedule.sleep_cron }) : null,
    schedule.wake_cron ? t('row.wake', { cron: schedule.wake_cron }) : null,
    schedule.next_sleep
      ? t('row.nextSleep', { time: when(schedule.next_sleep) })
      : null,
    schedule.next_wake
      ? t('row.nextWake', { time: when(schedule.next_wake) })
      : null,
    schedule.last_result
      ? t('row.lastResult', { result: schedule.last_result })
      : null,
  ].filter(Boolean)
  return (
    <li className="flex flex-wrap items-center gap-x-3 gap-y-1 py-2">
      <span className="text-sm font-medium">{schedule.name}</span>
      <span
        className="min-w-0 flex-1 truncate text-sm"
        title={targets.join(', ')}
      >
        {targets.join(', ')}
      </span>
      {canDelete ? (
        <Button
          type="button"
          size="sm"
          variant="ghost"
          aria-label={t('row.templateLabel', { name: schedule.name })}
          onClick={() => {
            onTemplate(schedule)
          }}
        >
          {t('row.template')}
        </Button>
      ) : null}
      {canDelete ? (
        <Button
          type="button"
          size="sm"
          variant={confirming ? 'destructive' : 'ghost'}
          disabled={remove.isPending}
          aria-label={t(confirming ? 'row.confirmLabel' : 'row.deleteLabel', {
            name: schedule.name,
          })}
          onBlur={() => {
            setConfirming(false)
          }}
          onClick={() => {
            if (confirming) remove.mutate(schedule.id)
            else setConfirming(true)
          }}
        >
          {t(confirming ? 'row.confirm' : 'row.delete')}
        </Button>
      ) : null}
      <span className="w-full text-xs text-muted-foreground">
        {details.join(' · ')}
      </span>
      {remove.error ? (
        <span role="alert" className="w-full text-sm text-destructive">
          {remove.error.message}
        </span>
      ) : null}
    </li>
  )
}

/** SleepSchedulesSection lists, creates and deletes sleep schedules; it loads only once opened. */
export default function SleepSchedulesSection() {
  const { t } = useTranslation('sleepSchedules')
  const [open, setOpen] = useState(false)
  const canDeploy = useCanDeploy()
  const [template, setTemplate] = useState<SleepSchedule | undefined>()
  const { data, error, isPending } = useSleepSchedules(open)
  return (
    <details
      className="rounded-lg border border-border bg-card px-4 py-2"
      onToggle={(e) => {
        setOpen(e.currentTarget.open)
      }}
    >
      <summary className="cursor-pointer py-1 text-sm font-semibold">
        {t('title')}
      </summary>
      {open ? (
        <div className="space-y-3 pb-2">
          <p className="text-xs text-muted-foreground">{t('rules')}</p>
          {error ? (
            <p role="alert" className="text-sm text-destructive">
              {error.message}
            </p>
          ) : isPending ? (
            <p role="status" className="text-sm text-muted-foreground">
              {t('loading')}
            </p>
          ) : data.length === 0 ? (
            <p className="text-sm text-muted-foreground">{t('empty')}</p>
          ) : (
            <ul className="divide-y divide-border">
              {data.map((s) => (
                <ScheduleRow
                  key={s.id}
                  schedule={s}
                  canDelete={canDeploy}
                  onTemplate={setTemplate}
                />
              ))}
            </ul>
          )}
          {canDeploy && !error ? (
            <Suspense
              fallback={
                <p role="status" className="text-sm text-muted-foreground">
                  {t('loading')}
                </p>
              }
            >
              <SleepScheduleEditor
                key={template?.id ?? 'new'}
                template={template}
              />
            </Suspense>
          ) : null}
        </div>
      ) : null}
    </details>
  )
}

// ref: adea3a433093

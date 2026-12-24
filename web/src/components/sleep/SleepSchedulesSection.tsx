import { Summary } from '@/components/ui/summary'
import { lazy, Suspense, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { useCanDeploy } from '../../hooks/useCanDeploy'
import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'
import {
  usePauseSleepSchedule,
  useResumeSleepSchedule,
  useRunSleepSchedule,
  useSleepScheduleActions,
  useSleepSchedules,
  type SleepRunAction,
  type SleepSchedule,
} from '../../queries/sleepSchedules'
import { ClipReveal } from '@/components/ui/ClipReveal'
const SleepScheduleEditor = lazy(() => import('./SleepScheduleEditor'))

function ScheduleRow({
  schedule,
  canDelete,
  onTemplate,
  onEdit,
}: {
  schedule: SleepSchedule
  canDelete: boolean
  onTemplate: (s: SleepSchedule) => void
  onEdit: (s: SleepSchedule) => void
}) {
  const { i18n } = useTranslation('sleepSchedules')
  const t = useUntypedNamespaceT('sleepSchedules')
  const { remove } = useSleepScheduleActions()
  const pause = usePauseSleepSchedule()
  const resume = useResumeSleepSchedule()
  const run = useRunSleepSchedule()
  const toggle = schedule.enabled ? pause : resume
  const ran = run.data?.schedule.last_result
  const error = remove.error ?? toggle.error ?? run.error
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
    // The run-now status line already says it; repeating it here read as two runs.
    schedule.last_result && schedule.last_result !== ran
      ? t('row.lastResult', { result: schedule.last_result })
      : null,
  ].filter(Boolean)
  return (
    <li className="flex flex-wrap items-center gap-x-3 gap-y-1 py-2">
      <span
        className={
          schedule.enabled
            ? 'text-sm font-medium'
            : 'text-sm font-medium text-muted-foreground'
        }
      >
        {schedule.name}
      </span>
      {schedule.enabled ? null : (
        <span className="rounded border border-border px-1.5 text-xs text-muted-foreground">
          {t('row.paused')}
        </span>
      )}
      <span className="min-w-0 flex-1 truncate text-sm text-muted-foreground">
        <ClipReveal text={targets.join(', ')} />
        {targets.join(', ')}
      </span>
      {canDelete ? (
        <>
          <Button
            type="button"
            size="sm"
            variant="ghost"
            aria-label={t('row.editLabel', { name: schedule.name })}
            onClick={() => {
              onEdit(schedule)
            }}
          >
            {t('row.edit')}
          </Button>
          <Button
            type="button"
            size="sm"
            variant="ghost"
            disabled={toggle.isPending}
            aria-label={t(
              schedule.enabled ? 'row.pauseLabel' : 'row.resumeLabel',
              { name: schedule.name },
            )}
            onClick={() => {
              toggle.mutate(schedule.id)
            }}
          >
            {t(schedule.enabled ? 'row.pause' : 'row.resume')}
          </Button>
          {(['sleep', 'wake'] as SleepRunAction[]).map((action) => (
            <Button
              key={action}
              type="button"
              size="sm"
              variant="outline"
              disabled={run.isPending}
              aria-label={t(`row.${action}NowLabel`, { name: schedule.name })}
              onClick={() => {
                run.mutate({ id: schedule.id, action })
              }}
            >
              {t(`row.${action}Now`)}
            </Button>
          ))}
        </>
      ) : null}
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
      {ran ? (
        <span role="status" className="w-full text-xs text-muted-foreground">
          {t('row.ranResult', { result: ran })}
        </span>
      ) : null}
      {error ? (
        <span role="alert" className="w-full text-sm text-destructive">
          {error.message}
        </span>
      ) : null}
    </li>
  )
}

/** SleepSchedulesSection lists, creates and deletes sleep schedules; it loads only once opened. */
export default function SleepSchedulesSection() {
  const t = useUntypedNamespaceT('sleepSchedules')
  const [open, setOpen] = useState(false)
  const canDeploy = useCanDeploy()
  const editorRef = useRef<HTMLDivElement>(null)
  const [template, setTemplate] = useState<SleepSchedule | undefined>()
  const [editing, setEditing] = useState<SleepSchedule | undefined>()
  const { data, error, isPending } = useSleepSchedules(open)
  return (
    <details
      className="rounded-lg border border-border bg-card px-4 py-2"
      onToggle={(e) => {
        setOpen(e.currentTarget.open)
      }}
    >
      <Summary className="py-1 text-sm font-semibold">{t('title')}</Summary>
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
            <div className="flex flex-wrap items-center gap-3 text-sm text-muted-foreground">
              <span>{t('empty')}</span>
              {canDeploy ? (
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  onClick={() => {
                    editorRef.current
                      ?.querySelector<HTMLElement>('button, input, select')
                      ?.focus()
                  }}
                >
                  {t('emptyAction')}
                </Button>
              ) : null}
            </div>
          ) : (
            <ul className="divide-y divide-border">
              {data.map((s) => (
                <ScheduleRow
                  key={s.id}
                  schedule={s}
                  canDelete={canDeploy}
                  onTemplate={(x) => {
                    setEditing(undefined)
                    setTemplate(x)
                  }}
                  onEdit={setEditing}
                />
              ))}
            </ul>
          )}
          {canDeploy && !error ? (
            <div ref={editorRef}>
              <Suspense
                fallback={
                  <p role="status" className="text-sm text-muted-foreground">
                    {t('loading')}
                  </p>
                }
              >
                <SleepScheduleEditor
                  key={editing ? `edit-${editing.id}` : (template?.id ?? 'new')}
                  template={template}
                  editing={editing}
                  onDone={() => {
                    setEditing(undefined)
                  }}
                />
              </Suspense>
            </div>
          ) : null}
        </div>
      ) : null}
    </details>
  )
}

// ref: adea3a433093

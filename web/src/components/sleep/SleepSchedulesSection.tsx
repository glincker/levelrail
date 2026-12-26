import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { MoonGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { GlassTile } from '@/components/ui/glass-tile'
import { InfoTip } from '@/components/ui/info-tip'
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
      ? schedule.last_run_at
        ? t('row.lastResultAt', {
            time: when(schedule.last_run_at),
            result: schedule.last_result,
          })
        : t('row.lastResult', { result: schedule.last_result })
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

type Draft =
  | { kind: 'new'; template?: SleepSchedule }
  | { kind: 'edit'; schedule: SleepSchedule }

/** SleepSchedulesSection lists sleep schedules; the form opens only to create or edit one. */
export default function SleepSchedulesSection() {
  const t = useUntypedNamespaceT('sleepSchedules')
  const canDeploy = useCanDeploy()
  const [draft, setDraft] = useState<Draft | null>(null)
  const { data, error } = useSleepSchedules()
  const rows = data ?? []
  // Nothing to read and nothing to do here, so the page stays free of it.
  if (!error && (!data || (rows.length === 0 && !canDeploy))) return null
  const editing = draft?.kind === 'edit' ? draft.schedule : undefined
  const template = draft?.kind === 'new' ? draft.template : undefined
  return (
    <Card role="region" aria-label={t('title')} className="gap-2 py-3">
      <CardContent className="space-y-2">
        <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
          <GlassTile size="sm">
            <MoonGlassIcon />
          </GlassTile>
          <h2 className="flex items-center gap-1.5 text-sm font-medium">
            {t('title')}
            <InfoTip label={t('title')}>{t('rules')}</InfoTip>
          </h2>
          {error ? (
            <p role="alert" className="text-sm text-destructive">
              {error.message}
            </p>
          ) : rows.length === 0 ? (
            <p className="text-sm text-muted-foreground">{t('empty')}</p>
          ) : null}
          {canDeploy && !error && !draft ? (
            <Button
              type="button"
              size="sm"
              variant="outline"
              className="ml-auto"
              onClick={() => {
                setDraft({ kind: 'new' })
              }}
            >
              {t('emptyAction')}
            </Button>
          ) : null}
        </div>
        {rows.length > 0 ? (
          <ul className="divide-y divide-border">
            {rows.map((s) => (
              <ScheduleRow
                key={s.id}
                schedule={s}
                canDelete={canDeploy}
                onTemplate={(template) => {
                  setDraft({ kind: 'new', template })
                }}
                onEdit={(schedule) => {
                  setDraft({ kind: 'edit', schedule })
                }}
              />
            ))}
          </ul>
        ) : null}
        {draft ? (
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
                setDraft(null)
              }}
            />
          </Suspense>
        ) : null}
      </CardContent>
    </Card>
  )
}

// ref: adea3a433093

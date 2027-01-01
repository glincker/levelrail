import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { toast } from '@/components/ui/toast'
import { useActionFeedbackT } from '@/lib/useActionFeedbackT'
import { formatDateTime } from '@/lib/formatDate'
import { useErrorText } from '@/lib/errorText'
import { shortError } from '@/lib/plainError'
import { useIsRoot } from '../../hooks/useIsRoot'
import {
  useMailBackupSchedule,
  useSaveMailBackupSchedule,
  type MailBackupSchedule,
} from '../../queries/mailBackup'
import { CronPreview } from '../CronPreview'
import { LoadError } from '../LoadError'
import { PanelCard, Reason } from './mailPanelUi'

/** Scheduled mail backups: on or off, when (UTC), how many to keep, and the next run. */
export function MailBackupScheduleCard({ app }: { app: string }) {
  const { t } = useTranslation('mailServer')
  const q = useMailBackupSchedule(app)
  return (
    <PanelCard label={t('schedule.title')} title={t('schedule.title')}>
      {q.data?.cron ? (
        <ScheduleForm key={app} schedule={q.data} />
      ) : q.isError ? (
        <LoadError error={q.error} onRetry={() => void q.refetch()} />
      ) : (
        <p className="text-xs text-muted-foreground">{t('schedule.loading')}</p>
      )}
    </PanelCard>
  )
}

function ScheduleForm({ schedule }: { schedule: MailBackupSchedule }) {
  const { t } = useTranslation('mailServer')
  const id = useId()
  const canWrite = useIsRoot()
  const tf = useActionFeedbackT()
  const save = useSaveMailBackupSchedule()
  const errorText = useErrorText()
  const [enabled, setEnabled] = useState(schedule.enabled)
  const [cron, setCron] = useState(schedule.cron)
  const [keep, setKeep] = useState(String(schedule.keep))
  const count = Number(keep)
  const valid =
    cron.trim() !== '' &&
    Number.isInteger(count) &&
    count >= 1 &&
    count <= schedule.max_keep
  const why = canWrite ? undefined : t('backup.needsWrite')

  return (
    <form
      className="space-y-3 text-sm"
      onSubmit={(e) => {
        e.preventDefault()
        void save
          .mutateAsync({
            app: schedule.app,
            enabled,
            cron: cron.trim(),
            keep: count,
          })
          .then(
            () =>
              toast.add({ title: tf('mailScheduleSaved'), type: 'success' }),
            () => {},
          )
      }}
    >
      <label className="flex items-center gap-2">
        <input
          type="checkbox"
          checked={enabled}
          disabled={!canWrite}
          onChange={(e) => setEnabled(e.target.checked)}
        />
        {t('schedule.enable')}
      </label>
      <div className="flex flex-wrap items-end gap-3">
        <div className="flex flex-col gap-1">
          <label htmlFor={`${id}-cron`}>{t('schedule.cron')}</label>
          <Input
            id={`${id}-cron`}
            className="w-40 font-mono"
            value={cron}
            disabled={!canWrite}
            onChange={(e) => setCron(e.target.value)}
          />
        </div>
        <div className="flex flex-col gap-1">
          <label htmlFor={`${id}-keep`}>{t('schedule.keep')}</label>
          <Input
            id={`${id}-keep`}
            type="number"
            min={1}
            max={schedule.max_keep}
            className="w-24"
            value={keep}
            disabled={!canWrite}
            onChange={(e) => setKeep(e.target.value)}
          />
        </div>
        <Reason why={why}>
          <Button
            type="submit"
            size="sm"
            disabled={!canWrite || !valid || save.isPending}
          >
            {t('schedule.save')}
          </Button>
        </Reason>
      </div>
      {enabled ? <CronPreview cron={cron} timezone="UTC" /> : null}
      <p className="text-xs text-muted-foreground">{t('schedule.keepHint')}</p>
      <p className="text-xs" role="status">
        {schedule.enabled && schedule.next_run_at
          ? t('schedule.next', {
              when: formatDateTime(new Date(schedule.next_run_at)),
            })
          : t('schedule.off')}
      </p>
      {schedule.last_status ? (
        <p className="text-xs text-muted-foreground">
          {t(`schedule.last.${schedule.last_status}`, {
            when: schedule.last_run_at
              ? formatDateTime(new Date(schedule.last_run_at))
              : '',
          })}
        </p>
      ) : null}
      {schedule.last_error ? (
        <p title={schedule.last_error} className="text-xs text-tone-danger">
          {shortError(schedule.last_error)}
        </p>
      ) : null}
      {save.isError ? (
        <p role="alert" className="text-xs text-tone-danger">
          {errorText(save.error).message}
        </p>
      ) : null}
    </form>
  )
}

// ref: 7e51f1c7b07c

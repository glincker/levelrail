import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { scheduleQueryOptions } from '../queries/upgradeSchedule'
import { useBackupCoverage } from '../queries/backupCoverage'
import { formatDateTime } from '@/lib/formatDate'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { useBackupTargetsOptional } from '../queries/backupTargets'
import {
  useClearVolumeBackupSchedule,
  useSetVolumeBackupPaused,
  useSetVolumeBackupSchedule,
  useVolumeBackupSchedule,
} from '../queries/volumeBackupSchedule'
import {
  fromCron,
  scheduleRetentionSummary,
  toCron,
  type ScheduleFormValues,
} from '../lib/cronSchedule'
import { BackupScheduleFormView } from './BackupScheduleForm'
import { BackupSchedulePauseControl } from './BackupSchedulePauseControl'
import { VolumeSqliteCopies } from './VolumeSqliteCopies'

function toFieldValues(schedule: {
  target_id?: string
  schedule?: string
  retain?: number
  retain_days?: number
}): ScheduleFormValues {
  return {
    targetId: schedule.target_id ?? '',
    retain: String(schedule.retain ?? (schedule.schedule ? 0 : 7)),
    retainDays: String(schedule.retain_days ?? 0),
    ...fromCron(schedule.schedule),
  }
}

// VolumeBackupScheduleForm is BackupScheduleForm's exact app service
// volume counterpart, sharing BackupScheduleFormView for the UI itself:
// wired against the volume's own dedicated GET/PUT/DELETE
// .../backup-schedule endpoint instead of the fields riding along on the
// app resource itself (see queries/volumeBackupSchedule.ts's own header
// comment for why that endpoint exists at all).
export function VolumeBackupScheduleForm({
  appName,
  volumeName,
}: {
  appName: string
  volumeName: string
}) {
  const targets = useBackupTargetsOptional().data ?? []
  const scheduleQuery = useVolumeBackupSchedule(appName, volumeName)
  const setSchedule = useSetVolumeBackupSchedule(appName, volumeName)
  const clearSchedule = useClearVolumeBackupSchedule(appName, volumeName)
  const pauseSchedule = useSetVolumeBackupPaused(appName, volumeName)
  const schedule = scheduleQuery.data
  const scheduled = !!schedule?.schedule
  // Backup crons run on the server's clock, not the browser's.
  const serverZone = useQuery({ ...scheduleQueryOptions(), retry: false }).data
    ?.server_timezone
  const { t } = useTranslation('backups')
  const nextRun = useBackupCoverage(scheduled).data?.resources.find(
    (r) =>
      r.kind === 'volume' && r.app_name === appName && r.name === volumeName,
  )?.next_run

  // No backup targets to schedule against yet, or the existing schedule
  // hasn't loaded: BackupScheduleFormView already hides itself once
  // targets is empty, but this form's default values come from an async
  // query rather than an already-loaded prop, so it must wait for that
  // query before handing values down.
  if (targets.length === 0 || scheduleQuery.isLoading) {
    return null
  }

  // An unread schedule must not look like "none", and saving over it would drop settings.
  if (scheduleQuery.isError && !schedule) {
    return (
      <div className="flex flex-wrap items-center gap-3">
        <p role="alert" className="text-sm text-destructive">
          {t('volumeRestore.scheduleLoadError', {
            error: scheduleQuery.error.message,
          })}
        </p>
        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={() => void scheduleQuery.refetch()}
        >
          {t('volumeRestore.retry')}
        </Button>
      </div>
    )
  }

  function handleSubmit(values: ScheduleFormValues, zone?: string) {
    setSchedule.mutate(
      {
        timezone: zone?.trim() ?? '',
        target_id: values.targetId,
        schedule: toCron(values),
        retain: Math.round(Number(values.retain)),
        retain_days: Math.round(Number(values.retainDays)),
        // Leaving the path out would clear it and turn short-interval copies off.
        sqlite_path: schedule?.sqlite_path,
      },
      {
        onSuccess: () => {
          toast.add({ title: 'Backup schedule saved.', type: 'success' })
        },
        onError: (error) => {
          toast.add({
            title: 'Could not save backup schedule.',
            description: error.message,
            type: 'error',
          })
        },
      },
    )
  }

  function handleClear() {
    clearSchedule.mutate(undefined, {
      onSuccess: () => {
        toast.add({ title: 'Backup schedule removed.', type: 'success' })
      },
      onError: (error) => {
        toast.add({
          title: 'Could not remove backup schedule.',
          description: error.message,
          type: 'error',
        })
      },
    })
  }

  const upcoming =
    nextRun && !schedule?.paused
      ? ` ${t('volumeRestore.nextRun', { when: formatDateTime(new Date(nextRun)) })}`
      : ''
  const summary = scheduled
    ? `Runs on schedule "${schedule?.schedule}", ${scheduleRetentionSummary(schedule?.retain, schedule?.retain_days)}.${upcoming}`
    : 'No recurring backup configured for this volume.'

  return (
    <BackupScheduleFormView
      idPrefix="volume-backup-schedule"
      timeZone={serverZone}
      savedZone={schedule?.timezone ?? ''}
      values={toFieldValues(schedule ?? {})}
      scheduled={scheduled}
      summary={summary}
      targets={targets}
      submitPending={setSchedule.isPending}
      submitError={setSchedule.isError ? setSchedule.error.message : null}
      clearPending={clearSchedule.isPending}
      onSubmit={handleSubmit}
      onClear={handleClear}
      clearTarget={`${appName}/${volumeName}`}
      pause={
        scheduled ? (
          <BackupSchedulePauseControl
            paused={schedule?.paused ?? false}
            mutation={pauseSchedule}
          />
        ) : null
      }
      footer={
        scheduled && schedule ? (
          <VolumeSqliteCopies
            key={schedule.sqlite_path ?? ''}
            appName={appName}
            volumeName={volumeName}
            schedule={schedule}
          />
        ) : null
      }
    />
  )
}

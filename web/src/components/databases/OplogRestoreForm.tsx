import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { RoleGate } from '@/components/ui/RoleGate'
import { toast } from '@/components/ui/toast'
import { formatDate } from '@/lib/format'
import { isoToLocalInputValue, localInputValueToISO } from '@/lib/pitrTime'
import { useBackupHistory } from '../../queries/backupHistory'
import {
  usePITRRestoreHistory,
  useTriggerPITRRestore,
} from '../../queries/pitr'
import type { OplogCapture } from '../../queries/oplogCapture'
import { ApiErrorAlert } from '../ApiErrorAlert'
import { PITRRestoreHistoryTableView } from '../PITRHistoryTables'

// Restores always create a new database, so there is nothing destructive to confirm.
export function OplogRestoreForm({
  databaseName,
  capture,
}: {
  databaseName: string
  capture: OplogCapture
}) {
  const history = usePITRRestoreHistory(databaseName)
  const records = history.data ?? []
  return (
    <div className="space-y-3">
      {capture.restore_available ? (
        <RestoreFields databaseName={databaseName} capture={capture} />
      ) : null}
      {records.length > 0 ? (
        <PITRRestoreHistoryTableView
          history={records}
          isLoading={history.isLoading}
        />
      ) : null}
    </div>
  )
}

function RestoreFields({
  databaseName,
  capture,
}: {
  databaseName: string
  capture: OplogCapture
}) {
  const { t } = useTranslation('oplog')
  const backups = useBackupHistory(databaseName)
  const restore = useTriggerPITRRestore(databaseName)
  const [targetLocal, setTargetLocal] = useState('')
  const [newName, setNewName] = useState(`${databaseName}-restore`)

  const start = capture.captured_start ?? ''
  const end = capture.captured_end ?? ''
  const targetISO = targetLocal ? localInputValueToISO(targetLocal) : null
  // The newest backup taken inside the captured range and finished before the target.
  const backup = targetISO
    ? (backups.data ?? [])
        .filter(
          (b) =>
            b.status === 'succeeded' &&
            Date.parse(b.started_at) > Date.parse(start) &&
            Date.parse(b.finished_at ?? '') < Date.parse(targetISO),
        )
        .sort((a, b) => Date.parse(b.started_at) - Date.parse(a.started_at))[0]
    : undefined
  const nameValid = newName.trim() !== '' && newName.trim() !== databaseName

  function submit() {
    if (!targetISO || !backup) return
    restore.mutate(
      {
        base_backup_id: backup.id,
        target_time: targetISO,
        restore_as: newName.trim(),
      },
      {
        onSuccess: () => {
          setTargetLocal('')
          toast.add({ title: t('oplog.restoreStarted'), type: 'success' })
        },
      },
    )
  }

  return (
    <div className="space-y-2">
      <div className="flex flex-wrap items-start gap-3">
        <div className="w-full space-y-1 sm:w-64">
          <Label htmlFor="oplog-restore-time">{t('oplog.restoreTo')}</Label>
          <Input
            id="oplog-restore-time"
            type="datetime-local"
            step={1}
            min={start ? isoToLocalInputValue(start) : undefined}
            max={end ? isoToLocalInputValue(end) : undefined}
            value={targetLocal}
            onChange={(e) => {
              setTargetLocal(e.target.value)
            }}
          />
        </div>
        <div className="w-full space-y-1 sm:w-64">
          <Label htmlFor="oplog-restore-name">{t('oplog.restoreName')}</Label>
          <Input
            id="oplog-restore-name"
            autoComplete="off"
            spellCheck={false}
            value={newName}
            onChange={(e) => {
              setNewName(e.target.value)
            }}
          />
        </div>
      </div>
      {targetISO && backups.isSuccess ? (
        <p className="text-xs text-muted-foreground">
          {backup
            ? t('oplog.restoreFrom', {
                when: formatDate(backup.started_at, '-'),
              })
            : t('oplog.restoreNoBackup')}
        </p>
      ) : null}
      {restore.isError ? <ApiErrorAlert error={restore.error} /> : null}
      <RoleGate ability="root">
        <Button
          type="button"
          size="sm"
          disabled={!nameValid || !backup || restore.isPending}
          onClick={submit}
        >
          {t('oplog.restore')}
        </Button>
      </RoleGate>
    </div>
  )
}

// ref: 8d02c531654d

import { useId, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { useQuery, type UseMutationResult } from '@tanstack/react-query'
import { RestoreGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Checkbox } from '@/components/ui/checkbox'
import { Label } from '@/components/ui/label'
import { databaseDetailQueryOptions } from '../queries/databases'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Button } from '@/components/ui/button'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { toast } from '@/components/ui/toast'
import { RestorePreviewPanel } from './RestorePreviewPanel'
import { BackupContents } from './databases/BackupContents'
import { useLinkedApps } from './databases/useLinkedApps'
import { RestoreEstimateLine } from './databases/RestoreEstimateLine'
import { useTriggerRestore } from '../queries/restoreHistory'
import { useRestorePreview } from '../queries/restorePreview'
import type { ApiError } from '../lib/apiError'
import type { BackupHistoryRecord } from '../types/backupHistory'
import type { RestoreHistoryRecord } from '../types/restoreHistory'

// One succeeded backup's restore action, triggered from a row in
// BackupsSection's history table. POST /api/v1/databases/{name}/restore
// (internal/api/restore.go's handleTriggerRestore) is the single most
// destructive endpoint in this API: it overwrites the database's live
// data in place, with no undo beyond restoring again from a different
// backup. DeleteAppDialog/DeleteDatabaseDialog/DeleteBackupTargetDialog
// all gate their own, lower-stakes destructive actions behind a confirm
// dialog with a Cancel/Delete button pair; this dialog goes one step
// further, the same way handleTriggerRestore's own AbilityRoot gate goes
// one step further than those routes' AbilityWrite/AbilityWriteSensitive:
// the confirm button stays disabled until the operator types the
// database's own name into a field, exactly matching it, character for
// character. A misclick can't fire this request; only a deliberate,
// readable action can.
export function RestoreBackupDialog({
  databaseName,
  backup,
}: {
  databaseName: string
  backup: BackupHistoryRecord
}) {
  const { t } = useTranslation('restorePreview')
  const optionId = useId()
  const [safety, setSafety] = useState(true)
  const [pauseApps, setPauseApps] = useState(false)
  // The backup goes to the database's saved storage, so without one there is no option.
  const detail = useQuery({
    ...databaseDetailQueryOptions(databaseName),
    retry: false,
  })
  const canBackUp = Boolean(detail.data?.backup_target_id)
  const [excluded, setExcluded] = useState<ReadonlySet<string>>(new Set())
  const contents = backup.contents ?? []
  const chosen = contents
    .map((c) => c.database)
    .filter((name) => !excluded.has(name))
  const triggerRestore = useTriggerRestore(
    databaseName,
    canBackUp && safety,
    chosen.length < contents.length ? chosen : undefined,
    pauseApps,
  )
  // Only SQL engines record what they hold.
  const listsDatabases = ['postgres', 'mysql', 'mariadb'].includes(
    detail.data?.engine ?? '',
  )
  function toggle(database: string, include: boolean) {
    setExcluded((current) => {
      const next = new Set(current)
      if (include) {
        next.delete(database)
      } else {
        next.add(database)
      }
      return next
    })
  }
  return (
    <ConfirmRestoreDialog
      blocked={contents.length > 0 && chosen.length === 0}
      onClose={() => {
        setExcluded(new Set())
        setPauseApps(false)
      }}
      options={
        <>
          <RestoreEstimateLine databaseName={databaseName} />
          {listsDatabases ? (
            <BackupContents
              contents={contents}
              excluded={excluded}
              onToggle={toggle}
            />
          ) : null}
          <PauseAppsOption
            databaseName={databaseName}
            checked={pauseApps}
            onChange={setPauseApps}
          />
          {canBackUp ? (
            <div className="flex items-start gap-2 rounded-md border border-border p-3">
              <Checkbox
                id={optionId}
                checked={safety}
                onCheckedChange={(next) => {
                  setSafety(next === true)
                }}
                className="mt-0.5"
              />
              <div className="space-y-1">
                <Label htmlFor={optionId}>{t('safetyBackup.label')}</Label>
                <p className="text-xs text-muted-foreground">
                  {t('safetyBackup.hint')}
                </p>
              </div>
            </div>
          ) : null}
        </>
      }
      target={databaseName}
      confirmInputId="restore-confirm-name"
      kind="database"
      backupId={backup.id}
      triggerRestore={triggerRestore}
      previewDatabase={databaseName}
    />
  )
}

// Rendered only in the open dialog, so links are read when they matter.
function PauseAppsOption({
  databaseName,
  checked,
  onChange,
}: {
  databaseName: string
  checked: boolean
  onChange: (next: boolean) => void
}) {
  const { t } = useTranslation('restorePreview')
  const id = useId()
  const { apps } = useLinkedApps(databaseName)
  if (apps.length === 0) {
    return null
  }
  return (
    <div className="flex items-start gap-2 rounded-md border border-border p-3">
      <Checkbox
        id={id}
        checked={checked}
        onCheckedChange={(next) => {
          onChange(next === true)
        }}
        className="mt-0.5"
      />
      <div className="space-y-1">
        <Label htmlFor={id}>
          {t('pauseApps.label', { count: apps.length })}
        </Label>
        <p className="text-xs text-muted-foreground">
          {t('pauseApps.hint', { apps: apps.join(', ') })}
        </p>
      </div>
    </div>
  )
}

// Shared between RestoreBackupDialog and RestoreVolumeBackupDialog: same
// type-the-target-name-to-confirm dialog for both resource kinds, only
// the target string, kind, and the mutation backing "Restore" differ
// between callers.
export function ConfirmRestoreDialog({
  target,
  confirmInputId,
  kind,
  backupId,
  triggerRestore,
  previewDatabase,
  preview,
  onClose,
  note,
  options,
  blocked,
}: {
  // Keeps confirm disabled when the choices leave nothing to do.
  blocked?: boolean
  // Choices shown above the confirmation field.
  options?: ReactNode
  target: string
  confirmInputId: string
  kind: 'database' | 'volume'
  backupId: string
  triggerRestore: UseMutationResult<RestoreHistoryRecord, ApiError, string>
  // Set for database restores only; a volume passes its own preview.
  previewDatabase?: string
  // Mounted only while the dialog is open, so closing it cancels the work.
  preview?: ReactNode
  // Runs whenever the dialog closes, so a caller can drop its own confirmations.
  onClose?: () => void
  note?: string
}) {
  const [open, setOpen] = useState(false)
  const [confirmText, setConfirmText] = useState('')
  const { t } = useTranslation('restorePreview')
  // Shares the panel's query, so this adds no request.
  const busy =
    useRestorePreview(
      previewDatabase ?? '',
      backupId,
      open && Boolean(previewDatabase),
    ).data?.busy ?? false

  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (!next) {
      setConfirmText('')
      triggerRestore.reset()
      onClose?.()
    }
  }

  const confirmed = confirmText === target

  return (
    <>
      <Button
        variant="outline"
        size="sm"
        onClick={() => {
          handleOpenChange(true)
        }}
      >
        <RestoreGlassIcon className="size-5" aria-hidden="true" />
        {t('dialog.trigger')}
      </Button>
      <ModalShell
        open={open}
        onOpenChange={handleOpenChange}
        size={preview ? 'md' : 'sm'}
        title={
          <span className="flex items-center gap-1.5 text-destructive">
            <TriangleAlertGlassIcon
              className="size-6 text-tone-warning"
              aria-hidden="true"
            />
            {t('dialog.title', { target })}
          </span>
        }
        subtitle={t(`dialog.body.${kind}`, { target })}
        focusBody
      >
        <div className="grid gap-4">
          {note ? (
            <p className="text-sm text-muted-foreground">{note}</p>
          ) : null}
          {open && previewDatabase ? (
            <RestorePreviewPanel
              databaseName={previewDatabase}
              backupId={backupId}
            />
          ) : null}
          {open ? preview : null}
          {options}
          <Field>
            <FieldLabel htmlFor={confirmInputId}>
              {t('dialog.confirmLabel', { target })}
            </FieldLabel>
            <Input
              id={confirmInputId}
              autoComplete="off"
              spellCheck={false}
              value={confirmText}
              onChange={(event) => {
                setConfirmText(event.target.value)
              }}
            />
          </Field>
          {triggerRestore.isError ? (
            <p role="alert" className="text-sm text-destructive">
              {triggerRestore.error.message}
            </p>
          ) : null}
          <ModalFooter>
            <Button
              type="button"
              variant="outline"
              onClick={() => {
                handleOpenChange(false)
              }}
            >
              {t('dialog.cancel')}
            </Button>
            <Button
              type="button"
              variant="destructive"
              disabled={
                !confirmed || busy || blocked || triggerRestore.isPending
              }
              onClick={() => {
                triggerRestore.mutate(backupId, {
                  onSuccess: () => {
                    setOpen(false)
                    setConfirmText('')
                    onClose?.()
                    toast.add({
                      title: t('dialog.started'),
                      description: t('dialog.startedHint'),
                      type: 'success',
                    })
                  },
                  onError: (error) => {
                    toast.add({
                      title: t('dialog.startFailed'),
                      description: error.message,
                      type: 'error',
                    })
                  },
                })
              }}
            >
              {triggerRestore.isPending
                ? t('dialog.starting')
                : t(`dialog.confirm.${kind}`)}
            </Button>
          </ModalFooter>
        </div>
      </ModalShell>
    </>
  )
}

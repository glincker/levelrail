import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { RestoreGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group'
import { toast } from '@/components/ui/toast'
import { formatDate } from '../lib/format'
import { isoToLocalInputValue, localInputValueToISO } from '../lib/pitrTime'
import { useTriggerPITRRestore } from '../queries/pitr'
import { useDatabases } from '../queries/databases'
import { databaseNameProblem } from '../lib/formChecks'
import { FieldProblem } from './FieldProblem'
import type { ApiError } from '../lib/apiError'
import type { BaseBackupHistoryRecord, PITRStatus } from '../types/pitr'

type RestoreMode = 'in_place' | 'new_database'

interface PITRPostgresRestoreDialogProps {
  databaseName: string
  pitrWindow: PITRStatus | undefined
  succeededBackups: BaseBackupHistoryRecord[]
  // Opens the dialog with this time filled in, from a deploy's restore link.
  restoreAt?: string
}

export function PITRPostgresRestoreDialog({
  databaseName,
  pitrWindow,
  succeededBackups,
  restoreAt,
}: PITRPostgresRestoreDialogProps) {
  const { t } = useTranslation('databases')
  const [open, setOpen] = useState(
    Boolean(restoreAt && pitrWindow?.has_base_backup),
  )
  const [chosenMode, setChosenMode] = useState<RestoreMode | null>(null)
  const [confirmText, setConfirmText] = useState('')
  const [targetLocal, setTargetLocal] = useState(
    restoreAt ? isoToLocalInputValue(restoreAt) : '',
  )
  const [newName, setNewName] = useState(`${databaseName}-restore`)
  const triggerRestore = useTriggerPITRRestore(databaseName)

  const start = pitrWindow?.window_start
  const end = pitrWindow?.window_end
  const canRestore = Boolean(pitrWindow?.has_base_backup && start && end)
  const newAllowed = Boolean(
    pitrWindow?.restore_modes?.includes('new_database'),
  )
  // Default to the mode that cannot destroy data whenever the server offers it.
  const mode: RestoreMode = newAllowed
    ? (chosenMode ?? 'new_database')
    : 'in_place'
  const asNew = mode === 'new_database'

  const targetISO = targetLocal ? localInputValueToISO(targetLocal) : null
  const targetMs = targetISO ? new Date(targetISO).getTime() : null
  const outside =
    targetMs !== null &&
    start !== undefined &&
    end !== undefined &&
    (targetMs < new Date(start).getTime() || targetMs > new Date(end).getTime())

  // The newest base backup at or before the target needs the least WAL replay.
  const chosenBackup = useMemo(() => {
    if (targetMs === null) return null
    return (
      succeededBackups
        .filter((b) => new Date(b.started_at).getTime() <= targetMs)
        .sort(
          (a, b) =>
            new Date(b.started_at).getTime() - new Date(a.started_at).getTime(),
        )[0] ?? null
    )
  }, [succeededBackups, targetMs])

  const name = newName.trim()
  const databases = useDatabases(open)
  const problem =
    !asNew || triggerRestore.isPending || triggerRestore.isSuccess
      ? null
      : databaseNameProblem(
          name,
          databaseName,
          (databases.data ?? []).map((d) => d.name),
        )
  const ready = asNew ? name !== '' && !problem : confirmText === databaseName

  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (!next) {
      setChosenMode(null)
      setConfirmText('')
      setTargetLocal('')
      triggerRestore.reset()
    }
  }

  function submit() {
    if (!targetISO || !chosenBackup) return
    triggerRestore.mutate(
      {
        base_backup_id: chosenBackup.id,
        target_time: targetISO,
        ...(asNew ? { restore_as: name } : {}),
      },
      {
        onSuccess: () => {
          handleOpenChange(false)
          toast.add({
            title: t('pitrPostgres.startedTitle'),
            description: asNew
              ? t('pitrPostgres.startedNewBody', { name })
              : t('pitrPostgres.startedBody'),
            type: 'success',
          })
        },
        onError: (error: ApiError) => {
          toast.add({
            title: t('pitrPostgres.failedTitle'),
            description: error.message,
            type: 'error',
          })
        },
      },
    )
  }

  return (
    <>
      <Button
        variant="outline"
        size="sm"
        disabled={!canRestore}
        onClick={() => {
          handleOpenChange(true)
        }}
      >
        <RestoreGlassIcon className="size-5" aria-hidden="true" />
        {t('pitrPostgres.restoreButton')}
      </Button>
      <ModalShell
        open={open}
        onOpenChange={handleOpenChange}
        size="sm"
        title={
          <span className="flex items-center gap-1.5">
            {asNew ? null : (
              <TriangleAlertGlassIcon
                className="size-6 text-tone-warning"
                aria-hidden="true"
              />
            )}
            {t('pitrPostgres.title', { name: databaseName })}
          </span>
        }
        subtitle={
          asNew
            ? t('pitrPostgres.newDescription', { name: databaseName })
            : t('pitrPostgres.inPlaceDescription', { name: databaseName })
        }
        focusBody
      >
        <div className="grid gap-4">
          {newAllowed ? (
            <RadioGroup
              aria-label={t('pitrPostgres.modeLabel')}
              className="flex flex-wrap gap-4"
              value={mode}
              onValueChange={(value) => {
                setChosenMode(
                  value === 'in_place' ? 'in_place' : 'new_database',
                )
              }}
            >
              {(['new_database', 'in_place'] as const).map((value) => (
                <label key={value} className="flex items-center gap-2 text-sm">
                  <RadioGroupItem value={value} />
                  {t(`pitrPostgres.mode.${value}`)}
                </label>
              ))}
            </RadioGroup>
          ) : null}

          <Field>
            <FieldLabel htmlFor="pitr-target-time">
              {t('pitrPostgres.restoreTo')}
            </FieldLabel>
            <Input
              id="pitr-target-time"
              type="datetime-local"
              step={1}
              min={start ? isoToLocalInputValue(start) : undefined}
              max={end ? isoToLocalInputValue(end) : undefined}
              aria-invalid={outside}
              value={targetLocal}
              onChange={(event) => {
                setTargetLocal(event.target.value)
              }}
            />
            <FieldDescription>
              {start && end
                ? t('pitrPostgres.window', {
                    start: formatDate(start, '-'),
                    end: formatDate(end, '-'),
                  })
                : null}
            </FieldDescription>
          </Field>

          {outside ? (
            <p role="alert" className="text-xs text-destructive">
              {t('pitrPostgres.outside')}
            </p>
          ) : null}
          {targetISO && !outside ? (
            chosenBackup ? (
              <p className="text-xs text-muted-foreground">
                {t('pitrPostgres.replayFrom', {
                  when: formatDate(chosenBackup.started_at, '-'),
                })}
              </p>
            ) : (
              <p role="alert" className="text-xs text-destructive">
                {t('pitrPostgres.noBackup')}
              </p>
            )
          ) : null}

          {asNew ? (
            <Field>
              <FieldLabel htmlFor="pitr-restore-new-name">
                {t('pitrPostgres.newName')}
              </FieldLabel>
              <Input
                id="pitr-restore-new-name"
                autoComplete="off"
                spellCheck={false}
                value={newName}
                aria-invalid={problem !== null}
                onChange={(event) => {
                  triggerRestore.reset()
                  setNewName(event.target.value)
                }}
              />
              <FieldProblem problem={problem} />
              <FieldDescription>
                {t('pitrPostgres.newNameHint')}
              </FieldDescription>
            </Field>
          ) : (
            <Field>
              <FieldLabel htmlFor="pitr-restore-confirm-name">
                {t('pitrPostgres.confirmLabel', { name: databaseName })}
              </FieldLabel>
              <Input
                id="pitr-restore-confirm-name"
                autoComplete="off"
                spellCheck={false}
                value={confirmText}
                onChange={(event) => {
                  setConfirmText(event.target.value)
                }}
              />
            </Field>
          )}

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
              {t('pitrPostgres.cancel')}
            </Button>
            <Button
              type="button"
              variant={asNew ? 'default' : 'destructive'}
              disabled={
                !ready || outside || !chosenBackup || triggerRestore.isPending
              }
              onClick={submit}
            >
              {triggerRestore.isPending
                ? t('pitrPostgres.submitting')
                : asNew
                  ? t('pitrPostgres.submitNew')
                  : t('pitrPostgres.submitInPlace')}
            </Button>
          </ModalFooter>
        </div>
      </ModalShell>
    </>
  )
}

// ref: ec1a7a3128d5

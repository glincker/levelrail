import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CopyGlassIcon } from '@thesvg/ui-react'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Button } from '@/components/ui/button'
import { Field, FieldHint, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { toast } from '@/components/ui/toast'
import { appVolumePrefix, mountableVolumeName } from '../lib/volumeSwitch'
import { useTriggerVolumeCloneRestore } from '../queries/volumeCloneRestore'
import type { BackupHistoryRecord } from '../types/backupHistory'

// One succeeded app service volume backup's "restore as new volume"
// action, mirroring CloneRestoreDialog's exact shape for the database
// resource kind: the safe alternative to RestoreVolumeBackupDialog's
// in-place restore. Creates a brand-new, standalone Docker volume (not
// attached to any app or app.yaml) and restores this backup into it,
// never touching the source volume's own live contents. Rendered
// alongside RestoreVolumeBackupDialog in the same backup history row
// (AppVolumeBackupsSection.tsx), a deliberately separate action rather
// than a mode flag on the same button, the same reasoning
// CloneRestoreDialog's own doc comment gives.
//
// Unlike CloneRestoreDialog there is no project/version picker here: a
// bare Docker volume has neither. The name starts as one the app can mount;
// left blank, the server generates a "clone-" name that it cannot.
export function VolumeCloneRestoreDialog({
  appName,
  volumeName,
  backup,
}: {
  appName: string
  volumeName: string
  backup: BackupHistoryRecord
}) {
  const { t } = useTranslation('backups')
  const [open, setOpen] = useState(false)
  const [newVolumeName, setNewVolumeName] = useState('')
  const triggerCloneRestore = useTriggerVolumeCloneRestore(appName, volumeName)

  function handleOpenChange(next: boolean) {
    setOpen(next)
    setNewVolumeName(next ? mountableVolumeName(appName, volumeName) : '')
    if (!next) {
      triggerCloneRestore.reset()
    }
  }

  return (
    <>
      <Button
        variant="outline"
        size="sm"
        onClick={() => {
          handleOpenChange(true)
        }}
      >
        <CopyGlassIcon className="size-5" aria-hidden="true" />
        Restore as new volume
      </Button>
      <ModalShell
        open={open}
        onOpenChange={handleOpenChange}
        size="sm"
        title="Restore as a new volume"
        subtitle={
          <>
            Creates a brand-new, standalone Docker volume and restores this
            backup into it. &ldquo;{appName}/{volumeName}&rdquo;&apos;s own live
            contents are never touched. The new volume is not attached to any
            app: reference it by name to use it elsewhere.
          </>
        }
        focusBody
      >
        <div className="grid gap-4">
          <Field>
            <FieldLabel htmlFor="volume-clone-restore-new-name">
              New volume name (optional)
            </FieldLabel>
            <Input
              id="volume-clone-restore-new-name"
              autoComplete="off"
              spellCheck={false}
              value={newVolumeName}
              onChange={(event) => {
                setNewVolumeName(event.target.value)
              }}
            />
            <FieldHint>
              {t('restoreWizard.newNameHint', {
                prefix: appVolumePrefix(appName),
              })}
            </FieldHint>
          </Field>
          {triggerCloneRestore.isError ? (
            <p role="alert" className="text-sm text-destructive">
              {triggerCloneRestore.error.message}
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
              Cancel
            </Button>
            <Button
              type="button"
              disabled={triggerCloneRestore.isPending}
              onClick={() => {
                triggerCloneRestore.mutate(
                  {
                    backup_id: backup.id,
                    new_volume_name: newVolumeName.trim() || undefined,
                  },
                  {
                    onSuccess: (created) => {
                      setOpen(false)
                      setNewVolumeName('')
                      toast.add({
                        title: `Restoring backup into "${created.new_volume_name}".`,
                        description:
                          'This creates the new volume, then restores this backup into it.',
                        type: 'success',
                      })
                    },
                    onError: (error) => {
                      toast.add({
                        title: 'Could not start restore.',
                        description: error.message,
                        type: 'error',
                      })
                    },
                  },
                )
              }}
            >
              {triggerCloneRestore.isPending
                ? 'Starting...'
                : 'Restore as new volume'}
            </Button>
          </ModalFooter>
        </div>
      </ModalShell>
    </>
  )
}

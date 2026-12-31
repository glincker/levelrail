import { useState } from 'react'
import { useNavigate } from '@tanstack/react-router'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { useUndoDeleteToast } from './apps/useUndoDeleteToast'
import { DeleteBackupPanel } from './backups/DeleteBackupPanel'
import { DeleteDataOption } from './backups/DeleteDataOption'
import { useDeleteBackupGate } from './backups/useDeleteBackupGate'
import { DeleteLinkedApps } from './databases/LinkedAppsConfirm'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast, toastAction } from '@/components/ui/toast'
import { ApiError } from '@/lib/apiError'
import { appKeys, restartApp } from '../queries/apps'
import { useDeleteDatabase } from '../queries/databases'

const CONFLICT_STATUS = 409

// DELETE /api/v1/databases/{name}. The name must be typed. A 409 means apps
// still connect to it, so the same dialog offers an explicit "delete anyway".
export function DeleteDatabaseDialog({
  name,
  open,
  onOpenChange,
}: {
  name: string
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { t } = useTranslation('databases')
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const deleteDatabase = useDeleteDatabase()
  const offerUndo = useUndoDeleteToast()
  const [deleteData, setDeleteData] = useState(false)
  const backup = useDeleteBackupGate(name, [{ kind: 'database', name }], open)
  const inUse =
    deleteDatabase.error instanceof ApiError &&
    deleteDatabase.error.status === CONFLICT_STATUS

  async function restartApps(apps: string[]) {
    await Promise.all(
      apps.map(async (app) => {
        try {
          const updated = await restartApp(app)
          queryClient.setQueryData(appKeys.detail(app), updated)
          toast.add({
            title: t('delete.restarted', { app }),
            type: 'success',
          })
        } catch (err) {
          toast.add({
            title: t('delete.restartFailed', { app }),
            description: err instanceof Error ? err.message : undefined,
            type: 'error',
          })
        }
      }),
    )
  }

  function handleOpenChange(next: boolean) {
    onOpenChange(next)
    if (!next) {
      deleteDatabase.reset()
      setDeleteData(false)
      backup.setWaived(false)
    }
  }

  const error = deleteDatabase.isError
    ? inUse
      ? `${t('delete.inUseTitle')}. ${deleteDatabase.error.message} ${t('delete.inUseDescription')}`
      : deleteDatabase.error.message
    : null

  return (
    <ConfirmDialog
      open={open}
      onOpenChange={handleOpenChange}
      title={t('delete.title', { name })}
      description={t(
        deleteData ? 'delete.descriptionWithData' : 'delete.description',
      )}
      consequences={[t('delete.typedHint')]}
      requireTyped={name}
      tone="destructive"
      confirmLabel={inUse ? t('delete.confirmAnyway') : t('delete.confirm')}
      pendingLabel={t('delete.deleting')}
      cancelLabel={t('delete.cancel')}
      pending={deleteDatabase.isPending}
      error={error}
      confirmDisabled={backup.blocked}
      onConfirm={() => {
        if (backup.blocked) return
        deleteDatabase.mutate(
          { name, force: inUse, deleteData },
          {
            onSuccess: ({ dataKept, detached, detachFailed }) => {
              onOpenChange(false)
              const description = [
                detached.length > 0
                  ? t('delete.detached', { apps: detached.join(', ') })
                  : '',
                detachFailed
                  ? t('delete.detachFailed', { failed: detachFailed })
                  : '',
                dataKept,
              ]
                .filter(Boolean)
                .join(' ')
              const apps = [...new Set(detached)]
              const id = toast.add({
                title: t('delete.toast', { name }),
                description: description || undefined,
                type: dataKept || detachFailed ? 'warning' : 'success',
                ...(apps.length > 0 && {
                  timeout: 0,
                  actionProps: toastAction(t('delete.restartThese'), () => {
                    toast.close(id)
                    void restartApps(apps)
                  }),
                }),
              })
              void offerUndo('database', name)
              void navigate({ to: '/databases' })
            },
          },
        )
      }}
    >
      <DeleteLinkedApps name={name} />
      <DeleteDataOption
        kind="database"
        checked={deleteData}
        onCheckedChange={setDeleteData}
      />
      <DeleteBackupPanel gate={backup} />
    </ConfirmDialog>
  )
}

import { LoadError } from '@/components/LoadError'
import { useState } from 'react'
import type { DialogControl } from './dialogControl'
import { useNavigate } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { TrashGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast, toastAction } from '@/components/ui/toast'
import { useQuery } from '@tanstack/react-query'
import { appDetailQueryOptions, useDeleteApp } from '../queries/apps'
import { useBackupCoverage } from '../queries/backupCoverage'
import { useAppRemovalPlan, type CleanupKind } from '../queries/removalPlan'
import { AppDependentsNote } from './apps/AppDependentsNote'
import { RemovalPlan } from './apps/RemovalPlan'
import { toastLeftovers } from './apps/removalToast'
import { useUndoDeleteToast } from './apps/useUndoDeleteToast'
import { CliHints } from './cli/CliHints'
import { activeClient } from '../lib/cliCommand'
import { shellArg } from '../lib/certHub'
import { DeleteBackupPanel } from './backups/DeleteBackupPanel'
import { DeleteDataOption } from './backups/DeleteDataOption'
import { DeleteVolumeList } from './backups/DeleteVolumeList'
import { useDeleteBackupGate } from './backups/useDeleteBackupGate'

// One app's delete action, split out of the detail route the same way
// DeleteDatabaseDialog is split out of routes/databases/$name.tsx. DELETE
// /api/v1/apps/{name} (internal/api/apps.go's handleDeleteApp) is
// destructive and irreversible, so this is a confirm dialog. A 202 (app
// deleted, container cleanup still retrying) shows a warning toast. On
// success, navigates back to /apps.
export function DeleteAppDialog({
  name,
  control,
}: {
  name: string
  control?: DialogControl
}) {
  const [internalOpen, setInternalOpen] = useState(false)
  const open = control?.open ?? internalOpen
  const setOpen = (next: boolean) => {
    setInternalOpen(next)
    control?.onOpenChange?.(next)
  }
  const navigate = useNavigate()
  const { t } = useTranslation('common')
  const deleteApp = useDeleteApp()
  const offerUndo = useUndoDeleteToast()
  const [deleteData, setDeleteData] = useState(false)
  const [cleanup, setCleanup] = useState<CleanupKind[]>([])
  const plan = useAppRemovalPlan(name, open)
  const detail = useQuery({ ...appDetailQueryOptions(name), enabled: open })
  const coverage = useBackupCoverage(open)
  const volumes = detail.data?.volumes?.length ?? 0
  const backup = useDeleteBackupGate(
    name,
    (detail.data?.volumes ?? []).map((v) => ({
      kind: 'volume' as const,
      app: name,
      name: v.name,
    })),
    open,
  )
  const hasCopy =
    backup.status === 'succeeded' ||
    (coverage.data?.resources ?? []).some(
      (row) =>
        row.kind === 'volume' && row.app_name === name && row.backup_count > 0,
    )
  // Backups are kept by retention days unless the owner also deletes the data.
  const retention =
    deleteData || !hasCopy ? 0 : (coverage.data?.defaults.retain_days ?? 0)

  const cli = `${activeClient()} apps`
  const arg = shellArg(name)
  const deleteFlags = [
    deleteData ? ` --delete-data --confirm ${arg}` : '',
    cleanup.length > 0 ? ` --cleanup ${cleanup.join(',')}` : '',
  ].join('')

  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (!next) {
      deleteApp.reset()
      setDeleteData(false)
      setCleanup([])
      backup.setWaived(false)
    }
  }

  return (
    <>
      {control?.hideTrigger ? null : (
        <Button
          variant="destructive"
          size="sm"
          onClick={() => {
            setOpen(true)
          }}
        >
          <TrashGlassIcon className="size-5" aria-hidden="true" />
          {t('deleteApp.trigger')}
        </Button>
      )}
      <ConfirmDialog
        open={open}
        onOpenChange={handleOpenChange}
        tone="destructive"
        title={t('deleteApp.title', { name })}
        description={t('deleteApp.description')}
        requireTyped={name}
        impact={{
          volumes: deleteData ? volumes : 0,
          domains: detail.data?.domains?.length ?? 0,
          backupRetentionDays: retention,
        }}
        confirmLabel={t('deleteApp.confirm', { name })}
        pendingLabel={t('deleteApp.deleting')}
        pending={deleteApp.isPending}
        error={deleteApp.isError ? deleteApp.error.message : null}
        confirmDisabled={backup.blocked}
        onConfirm={() => {
          if (backup.blocked) return
          deleteApp.mutate(
            { name, deleteData, cleanup },
            {
              onSuccess: (result) => {
                setOpen(false)
                if (result.pendingApproval) {
                  toast.add({
                    title: t('deleteApp.heldTitle', { name }),
                    description: t('held.message'),
                    type: 'info',
                    actionProps: toastAction(t('held.link'), () => {
                      void navigate({ to: '/approvals' })
                    }),
                  })
                  return
                }
                toast.add(
                  result.teardownPending
                    ? {
                        title: t('deleteApp.pendingTitle', { name }),
                        description: t('deleteApp.pendingDescription', {
                          reason: result.error,
                        }),
                        type: 'warning',
                      }
                    : {
                        title: t('deleteApp.deleted', { name }),
                        description: result.dataKept || undefined,
                        type: result.dataKept ? 'warning' : 'success',
                      },
                )
                toastLeftovers(name, result.leftovers)
                void offerUndo('app', name)
                void navigate({ to: '/apps' })
              },
            },
          )
        }}
      >
        <div className="flex items-center justify-between gap-2">
          <p className="text-xs text-muted-foreground">
            {t('deleteApp.cliNote')}
          </p>
          <CliHints
            title={t('deleteApp.cliTitle')}
            items={[
              {
                id: 'export',
                label: t('deleteApp.cliExport'),
                command: `${cli} export ${arg}`,
              },
              {
                id: 'delete',
                label: t('deleteApp.cliDelete'),
                command: `${cli} delete ${arg}${deleteFlags}`,
              },
            ]}
          />
        </div>
        <AppDependentsNote name={name} open={open} />
        <DeleteDataOption
          kind="app"
          checked={deleteData}
          onCheckedChange={setDeleteData}
        />
        {detail.isError ? (
          <LoadError
            error={detail.error}
            onRetry={() => void detail.refetch()}
          />
        ) : null}
        {deleteData ? (
          <DeleteVolumeList app={name} volumes={detail.data?.volumes ?? []} />
        ) : null}
        <DeleteBackupPanel gate={backup} />
        <RemovalPlan plan={plan} value={cleanup} onChange={setCleanup} />
      </ConfirmDialog>
    </>
  )
}

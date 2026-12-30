import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  DatabaseGlassIcon,
  RotateCcwGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { DialogDescription, DialogTitle } from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { toast } from '@/components/ui/toast'
import { RelativeTime } from './kit'
import { RollbackImpactPanel } from './RollbackImpactPanel'
import {
  usePredeploySnapshots,
  useRollbackDataPreview,
  useRollbackWithData,
} from '../queries/predeploySnapshot'
import { TruncatedText } from '@/components/ui/TruncatedText'

// Mirrors the server's usable-snapshot filter so the button is disabled before the 409.
function usableSnapshots<
  T extends {
    status: string
    engine?: string
    backup_id?: string
    restore_status?: string
  },
>(rows: T[]): T[] {
  return rows.filter(
    (p) =>
      p.engine !== 'volume' &&
      p.status === 'succeeded' &&
      Boolean(p.backup_id) &&
      p.restore_status !== 'running',
  )
}

export function RollbackWithDataDialog({
  appName,
  deployId,
  protectedEnv,
  open,
  onOpenChange,
}: {
  appName: string
  deployId: string
  protectedEnv: boolean
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { t } = useTranslation('deploys')
  const snapshots = usePredeploySnapshots(appName, open)
  const rollback = useRollbackWithData(appName)
  const [typed, setTyped] = useState('')

  const forDeploy = (snapshots.data ?? []).filter(
    (p) => p.deploy_id === deployId,
  )
  const usable = usableSnapshots(forDeploy)
  // The server rolls back to the release before this deploy, so that is what the panel compares.
  const targetId = usable[0]?.prior_deploy_id

  const preview = useRollbackDataPreview(
    appName,
    deployId,
    open && usable.length > 0 && !protectedEnv,
  )

  let blockedReason: string | null = null
  if (protectedEnv) blockedReason = t('rollbackWithData.reasonProtected')
  else if (snapshots.isPending) blockedReason = t('rollbackWithData.loading')
  else if (snapshots.isError)
    blockedReason = t('rollbackWithData.reasonLoadFailed')
  else if (usable.length === 0)
    blockedReason = t('rollbackWithData.reasonNoSnapshot')

  const noTarget =
    !protectedEnv &&
    !snapshots.isPending &&
    !snapshots.isError &&
    usable.length === 0

  function handleOpenChange(next: boolean) {
    onOpenChange(next)
    if (!next) {
      rollback.reset()
      setTyped('')
    }
  }

  return (
    <ModalShell open={open} onOpenChange={handleOpenChange} size="md" focusBody>
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle className="flex items-center gap-1.5">
            <DatabaseGlassIcon className="size-5" aria-hidden="true" />
            {t('rollbackWithData.title')}
          </DialogTitle>
          <DialogDescription>
            {t('rollbackWithData.description')}
          </DialogDescription>
        </ModalHeader>
        {usable.length > 0 ? (
          <ul
            aria-label={t('rollbackWithData.snapshotsLabel')}
            className="divide-y divide-border rounded-md border border-border text-sm"
          >
            {usable.map((p) => (
              <li
                key={p.id}
                className="flex items-center justify-between gap-3 px-3 py-2"
              >
                <TruncatedText
                  as="span"
                  text={p.database_name}
                  className="min-w-0 truncate font-medium text-foreground"
                />
                <span className="shrink-0 text-muted-foreground">
                  {t('rollbackWithData.takenAt')}{' '}
                  <RelativeTime at={p.created_at} />
                </span>
              </li>
            ))}
          </ul>
        ) : null}
        {usable.length > 0 ? (
          <RollbackImpactPanel
            appName={appName}
            targetDeployId={targetId}
            enabled={open}
            offerData={false}
          />
        ) : null}
        {blockedReason === null ? (
          <Alert variant="destructive">
            <TriangleAlertGlassIcon
              className="text-tone-warning"
              size="1.7em"
            />
            <AlertDescription>{t('rollbackWithData.warning')}</AlertDescription>
          </Alert>
        ) : null}
        {preview.data?.preview?.length ? (
          <ul
            aria-label={t('rollbackWithData.lostLabel')}
            className="space-y-1 text-sm text-muted-foreground"
          >
            {preview.data.preview.map((p) => (
              <li key={p.database}>
                {t('rollbackWithData.lost', {
                  database: p.database,
                  minutes: p.minutes_since_snapshot,
                })}
              </li>
            ))}
          </ul>
        ) : null}
        {preview.isPending && preview.fetchStatus === 'fetching' ? (
          <p role="status" className="text-sm text-muted-foreground">
            {t('rollbackWithData.previewLoading')}
          </p>
        ) : null}
        {preview.isError ? (
          <p role="alert" className="text-sm text-muted-foreground">
            {t('rollbackWithData.previewFailed')}
          </p>
        ) : null}
        {blockedReason === null ? (
          <label className="flex min-w-0 flex-col gap-1 text-sm">
            <span>
              {t('rollbackWithData.typeToConfirm', { name: appName })}
            </span>
            <Input
              value={typed}
              onChange={(e) => setTyped(e.target.value)}
              autoComplete="off"
              className="w-full min-w-0"
            />
          </label>
        ) : null}
        {noTarget ? (
          <p className="text-sm font-medium text-foreground">
            {t('rollbackWithData.noTarget')}
          </p>
        ) : null}
        {blockedReason ? (
          <p role="status" className="text-sm text-muted-foreground">
            {blockedReason}
          </p>
        ) : null}
        {rollback.isError ? (
          <Alert variant="destructive">
            <TriangleAlertGlassIcon
              className="text-tone-warning"
              size="1.7em"
            />
            <AlertDescription>{rollback.error.message}</AlertDescription>
          </Alert>
        ) : null}
        <ModalFooter>
          <Button
            type="button"
            variant="outline"
            onClick={() => handleOpenChange(false)}
          >
            {t('rollbackWithData.cancel')}
          </Button>
          <Button
            type="button"
            variant="destructive"
            disabled={
              blockedReason !== null || rollback.isPending || typed !== appName
            }
            onClick={() => {
              rollback.mutate(
                { deployId, confirm: typed },
                {
                  onSuccess: () => {
                    handleOpenChange(false)
                    toast.add({
                      title: t('rollbackWithData.started'),
                      type: 'success',
                    })
                  },
                },
              )
            }}
          >
            <RotateCcwGlassIcon className="size-5" aria-hidden="true" />
            {rollback.isPending
              ? t('rollbackWithData.working')
              : t('rollbackWithData.confirm')}
          </Button>
        </ModalFooter>
      </div>
    </ModalShell>
  )
}

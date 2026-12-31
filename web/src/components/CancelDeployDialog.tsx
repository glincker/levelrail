import { useTranslation } from 'react-i18next'
import { BanGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { useCancelDeploy } from '../queries/deployControl'

// One deploy attempt's cancel confirm, split out of DeployAttemptsList's
// ActionMenu the same way DeleteAppDialog is split out of the app header.
// POST .../cancel stops a running build or drops a queued one; there is
// no undo once it fires, so this is a confirm dialog, not the one-click
// danger-tone menu item it used to be.
export function CancelDeployDialog({
  appName,
  deployId,
  running,
  open,
  onOpenChange,
}: {
  appName: string
  deployId: string
  running: boolean
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { t } = useTranslation('deploys')
  const cancelDeploy = useCancelDeploy(appName)

  function handleOpenChange(next: boolean) {
    onOpenChange(next)
    if (!next) {
      cancelDeploy.reset()
    }
  }

  return (
    <ModalShell
      open={open}
      onOpenChange={handleOpenChange}
      size="sm"
      title={
        <span className="flex items-center gap-1.5 text-destructive">
          <TriangleAlertGlassIcon
            className="size-6 text-tone-warning"
            aria-hidden="true"
          />
          {t('cancelDialog.title')}
        </span>
      }
      subtitle={running ? t('cancelDialog.running') : t('cancelDialog.queued')}
      focusBody
    >
      <div className="grid gap-4">
        {cancelDeploy.isError ? (
          <Alert variant="destructive">
            <TriangleAlertGlassIcon
              className="text-tone-warning"
              size="1.7em"
            />
            <AlertDescription>{cancelDeploy.error.message}</AlertDescription>
          </Alert>
        ) : null}
        <ModalFooter>
          <Button
            type="button"
            variant="outline"
            onClick={() => {
              handleOpenChange(false)
            }}
          >
            {t('cancelDialog.keep')}
          </Button>
          <Button
            type="button"
            variant="destructive"
            disabled={cancelDeploy.isPending}
            onClick={() => {
              cancelDeploy.mutate(deployId, {
                onSuccess: () => {
                  handleOpenChange(false)
                  toast.add({ title: t('cancelDialog.toast'), type: 'success' })
                },
              })
            }}
          >
            <BanGlassIcon className="size-5" aria-hidden="true" />
            {cancelDeploy.isPending
              ? t('cancelDialog.pending')
              : t('cancelDialog.confirm')}
          </Button>
        </ModalFooter>
      </div>
    </ModalShell>
  )
}

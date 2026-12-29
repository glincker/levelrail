import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { useCanDeploy } from '../hooks/useCanDeploy'
import { useRestartAppContainer } from '../queries/appContainers'

// Restarts one instance and shows the outcome next to the button.
export function RestartInstanceButton({
  appName,
  containerId,
  containerName,
}: {
  appName: string
  containerId: string
  containerName: string
}) {
  const { t } = useTranslation('appContainers', { keyPrefix: 'restart' })
  const canDeploy = useCanDeploy()
  const restart = useRestartAppContainer(appName)
  const [open, setOpen] = useState(false)
  if (!canDeploy) return null

  return (
    <span className="inline-flex flex-wrap items-center gap-2">
      <Button
        type="button"
        variant="outline"
        size="sm"
        disabled={restart.isPending}
        aria-label={t('actionFor', { container: containerName })}
        onClick={() => {
          restart.reset()
          setOpen(true)
        }}
      >
        {restart.isPending ? t('pending') : t('action')}
      </Button>
      {restart.isSuccess ? (
        <span role="status" className="text-xs text-muted-foreground">
          {t('done', { container: containerName })}
        </span>
      ) : null}
      {restart.isError ? (
        <span role="alert" className="text-xs text-destructive">
          {restart.error.message}
        </span>
      ) : null}
      <ConfirmDialog
        open={open}
        onOpenChange={setOpen}
        title={t('title')}
        description={t('body', { container: containerName })}
        confirmLabel={t('action')}
        onConfirm={() => {
          setOpen(false)
          restart.mutate(containerId)
        }}
      />
    </span>
  )
}

// ref: e4f05773e1be

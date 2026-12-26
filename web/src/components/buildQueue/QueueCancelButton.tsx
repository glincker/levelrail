import { useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import { useAbilities } from '@/hooks/useAbilities'
import { buildQueueKeys } from '../../queries/buildQueue'
import { cancelDeployment, deploymentKeys } from '../../queries/deployments'
import type { Deployment } from '../../types/deployment'

// Stops one queued or running build without killing the rest of the queue.
export function QueueCancelButton({
  app,
  deployId,
}: {
  app: string
  deployId: string
}) {
  const { t } = useTranslation('buildCenter')
  const { can } = useAbilities()
  const queryClient = useQueryClient()
  const [open, setOpen] = useState(false)
  const cancel = useMutation({
    meta: { errorToast: false },
    mutationFn: () => cancelDeployment({ app, id: deployId } as Deployment),
    onSuccess: () => {
      toast.add({
        title: t('queueCancel.done', { app }),
        type: 'success',
      })
      setOpen(false)
    },
    onSettled: () => {
      void queryClient.invalidateQueries({ queryKey: buildQueueKeys.all })
      void queryClient.invalidateQueries({ queryKey: deploymentKeys.all })
    },
  })
  if (!can('deploy')) return null

  return (
    <>
      <Button
        type="button"
        size="sm"
        variant="ghost"
        aria-label={t('queueCancel.label', { app })}
        onClick={() => {
          cancel.reset()
          setOpen(true)
        }}
      >
        {t('queueCancel.action')}
      </Button>
      <ConfirmDialog
        open={open}
        onOpenChange={setOpen}
        title={t('queueCancel.title', { app })}
        description={t('queueCancel.description')}
        confirmLabel={t('queueCancel.confirm')}
        pendingLabel={t('queueCancel.pending')}
        cancelLabel={t('queueCancel.keep')}
        tone="destructive"
        pending={cancel.isPending}
        error={cancel.error ? cancel.error.message : null}
        onConfirm={() => {
          cancel.mutate()
        }}
      />
    </>
  )
}

// ref: f7585ecd6ba3

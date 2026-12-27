import { useNavigate } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import type { DeployAttempt } from '../types/deployAttempt'
import type { EnvironmentResource } from '../types/environment'
import { isPendingApproval, useTriggerDeploy } from '../queries/deploys'
import { useRollbackToDeploy } from '../queries/deployControl'
import { unpinnedImage } from '../lib/imageDigest'
import { toast, toastAction } from '@/components/ui/toast'

export function useRollbackAttempt(
  appName: string,
  protectedEnv: EnvironmentResource | undefined,
  ackProtected: boolean,
) {
  const { t } = useTranslation('common')
  const navigate = useNavigate()
  const triggerDeploy = useTriggerDeploy(appName)
  const rollbackTo = useRollbackToDeploy(appName)

  const pending = triggerDeploy.isPending || rollbackTo.isPending
  const blocked = pending || (protectedEnv?.protected === true && !ackProtected)

  const rollback = (
    attempt: DeployAttempt,
    {
      requireExact = false,
      onSettled,
    }: { requireExact?: boolean; onSettled?: () => void } = {},
  ) => {
    const notify = (result: Parameters<typeof isPendingApproval>[0]) => {
      const pending = isPendingApproval(result)
      toast.add({
        title: pending
          ? t('deployHistory.promotedPending')
          : t('deployHistory.promoted'),
        description: `Redeploying ${unpinnedImage(attempt.image)}.`,
        type: 'success',
        actionProps: pending
          ? undefined
          : toastAction(t('actions.viewOverview'), () => {
              void navigate({
                to: '/apps/$name/overview',
                params: { name: appName },
              })
            }),
      })
    }
    // mutateAsync, not mutate callbacks: those are dropped if the caller unmounts.
    if (requireExact || attempt.image_digest) {
      void rollbackTo
        .mutateAsync({ deployId: attempt.id, confirm: ackProtected })
        .then(notify, (error: Error) => {
          toast.add({
            title: t('deployHistory.promoteFailed'),
            description: error.message,
            type: 'error',
          })
        })
        .finally(onSettled)
      return
    }
    void triggerDeploy
      .mutateAsync({ image: attempt.image, confirm: ackProtected })
      // The mutation cache already toasts this failure.
      .then(notify, () => undefined)
      .finally(onSettled)
  }

  return { rollback, blocked, pending }
}

// ref: c21f52ce367a

import { useNavigate } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import type { DeployAttempt } from '../types/deployAttempt'
import type { EnvironmentResource } from '../types/environment'
import { isPendingApproval, useTriggerDeploy } from '../queries/deploys'
import { useRollbackToDeploy } from '../queries/deployControl'
import { unpinnedImage } from '../lib/imageDigest'
import { toast, toastAction } from '@/components/ui/toast'

/** Rolls the app back to a past attempt: by digest when recorded, else by image tag. */
export function useRollbackAttempt(
  appName: string,
  protectedEnv: EnvironmentResource | undefined,
  ackProtected: boolean,
) {
  const { t } = useTranslation('common')
  const navigate = useNavigate()
  const triggerDeploy = useTriggerDeploy(appName)
  const rollbackTo = useRollbackToDeploy(appName)

  const blocked =
    triggerDeploy.isPending ||
    rollbackTo.isPending ||
    (protectedEnv?.protected === true && !ackProtected)

  const rollback = (attempt: DeployAttempt) => {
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
    if (attempt.image_digest) {
      rollbackTo.mutate(
        { deployId: attempt.id, confirm: ackProtected },
        {
          onSuccess: notify,
          onError: (error) =>
            toast.add({
              title: t('deployHistory.promoteFailed'),
              description: error.message,
              type: 'error',
            }),
        },
      )
      return
    }
    triggerDeploy.mutate(
      { image: attempt.image, confirm: ackProtected },
      { onSuccess: notify },
    )
  }

  return { rollback, blocked }
}

// ref: c21f52ce367a

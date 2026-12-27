import { useTranslation } from 'react-i18next'
import { ApiError } from '../lib/apiError'
import { redeployPulls } from '../lib/redeployPulls'
import { toast, toastAction } from '@/components/ui/toast'
import {
  isPendingApproval,
  nodeWaitOf,
  useTriggerDeploy,
} from '../queries/deploys'

/**
 * Redeploys the app's current image, pulling the newest one for a moving tag.
 * onViewApp, when given, adds a "view app" action to the success toast:
 * callers already on the app's own page (e.g. a retry button inside
 * DeployFailureSummaryCard) have no reason to pass it.
 */
export function useRedeployApp(
  name: string,
  image: string,
  options?: {
    onViewApp?: () => void
    onSuccess?: () => void
    /** The failed attempt being retried, sent as rerun_of. */
    rerunOf?: string
  },
) {
  const { t } = useTranslation('common')
  const { t: td } = useTranslation('smartDeploy')
  const triggerDeploy = useTriggerDeploy(name)
  const run = (pull: boolean) => {
    triggerDeploy.mutate(
      {
        image,
        pull,
        rerunOf: options?.rerunOf,
        queueWhileOffline: true,
      },
      {
        onSuccess: (result) => {
          options?.onSuccess?.()
          const wait = nodeWaitOf(result)
          if (wait) {
            toast.add({
              title: td('waiting.title', { node: wait.node }),
              description: td('waiting.body'),
              type: 'info',
            })
            return
          }
          const awaitingApproval = isPendingApproval(result)
          toast.add({
            title: awaitingApproval
              ? `Redeploy of "${name}" is waiting for approval.`
              : `Redeploying "${name}".`,
            type: 'success',
            actionProps:
              !awaitingApproval && options?.onViewApp
                ? toastAction(t('actions.viewApp'), options.onViewApp)
                : undefined,
          })
        },
        onError: (error) => {
          // The global handler already reports the error; this adds only the cached retry.
          if (!pull || (error instanceof ApiError && error.status === 423))
            return
          toast.add({
            title: error.message,
            type: 'error',
            actionProps: toastAction(t('actions.redeployCached'), () => {
              run(false)
            }),
          })
        },
      },
    )
  }
  return {
    isPending: triggerDeploy.isPending,
    redeploy: () => {
      run(!options?.rerunOf && redeployPulls(image))
    },
  }
}

import { useTranslation } from 'react-i18next'
import { toast, toastAction } from '@/components/ui/toast'
import { parseMigrationRefusal } from '@/lib/migrationFindings'
import { isPendingApproval, useTriggerDeploy } from '../queries/deploys'

/**
 * Re-triggers a deploy of the app's current image tag, with toasts.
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
  const { t: tSafety } = useTranslation('migrationSafety')
  const triggerDeploy = useTriggerDeploy(name)
  return {
    isPending: triggerDeploy.isPending,
    redeploy: () => {
      triggerDeploy.mutate(
        { image, rerunOf: options?.rerunOf },
        {
          onSuccess: (result) => {
            options?.onSuccess?.()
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
            const refusal = parseMigrationRefusal(error.message)
            toast.add(
              refusal
                ? {
                    title: tSafety('blockedTitle'),
                    description: refusal.findings
                      .map((f) => `${f.object}: ${f.message} ${f.safer}`.trim())
                      .join(' '),
                    type: 'error',
                  }
                : { title: error.message, type: 'error' },
            )
          },
        },
      )
    },
  }
}

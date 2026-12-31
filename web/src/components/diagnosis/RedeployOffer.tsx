import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { useAbilities } from '../../hooks/useAbilities'
import { fetchApp } from '../../queries/apps'
import { applyTriggerDeployResult, triggerDeploy } from '../../queries/deploys'

// Shown once a fix is saved: the running containers only pick it up on a redeploy.
export function RedeployOffer({ appName }: { appName: string }) {
  const { t } = useTranslation('fixit')
  const { can } = useAbilities()
  const queryClient = useQueryClient()
  const redeploy = useMutation({
    mutationFn: async () => {
      const app = await fetchApp(appName)
      const result = await triggerDeploy(appName, { image: app.image })
      applyTriggerDeployResult(queryClient, appName, result)
    },
    onSuccess: () => {
      toast.add({ title: t('actions.redeployStarted'), type: 'success' })
    },
    onError: (error) => toast.add({ title: error.message, type: 'error' }),
  })
  if (!can('deploy')) return null
  return (
    <Button
      type="button"
      size="sm"
      variant="outline"
      disabled={redeploy.isPending || redeploy.isSuccess}
      onClick={() => redeploy.mutate()}
    >
      {t('actions.redeploy')}
    </Button>
  )
}

// ref: 83a7c0c8362c

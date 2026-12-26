import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { useAbilities } from '@/hooks/useAbilities'
import { useRedeployApp } from '@/hooks/useRedeployApp'
import { useDeployDetail } from '@/queries/deployDetail'
import { ActionError } from './shared'
import { useRefreshFeed } from './useRefreshFeed'
import type { FixActionProps } from './shared'

export function RedeployAction({ feed }: FixActionProps) {
  const { t } = useTranslation('statusFix')
  const app = feed.params?.app ?? feed.subject
  const deployId = feed.params?.deploy ?? ''
  const allowed = useAbilities().can('deploy') && deployId !== ''
  const detail = useDeployDetail(app, deployId, allowed)
  const image = detail.data?.image ?? ''
  const retry = useRedeployApp(app, image, {
    rerunOf: deployId,
    onSuccess: useRefreshFeed(),
  })
  if (!allowed) return null
  return (
    <>
      {image ? (
        <Button
          size="sm"
          disabled={retry.isPending}
          aria-label={t('redeploy.label', { name: app })}
          onClick={retry.redeploy}
        >
          {t('redeploy.button')}
        </Button>
      ) : null}
      <ActionError error={detail.error} />
    </>
  )
}

// ref: fbd3d0927e03

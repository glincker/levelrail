import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { useGitSource } from '../../queries/gitSources'
import { useDeployGitSource } from '../../queries/gitSourceConnect'

/** Next step for a failed newest deploy: rebuild from git, or publish the files again. */
export default function DeployRetry({
  name,
  onPublish,
}: Readonly<{ name: string; onPublish: () => void }>) {
  const { t } = useTranslation('pagesSites')
  const source = useGitSource(name)
  const redeploy = useDeployGitSource(name)
  if (source.isPending) return null
  if (!source.data) {
    return (
      <Button size="xs" variant="outline" onClick={onPublish}>
        {t('recent.publishAgain')}
      </Button>
    )
  }
  return (
    <Button
      size="xs"
      variant="outline"
      disabled={redeploy.isPending}
      onClick={() =>
        redeploy.mutate(undefined, {
          onSuccess: () => toast.add({ title: t('git.card.redeployStarted') }),
          onError: (err) =>
            toast.add({
              title: t('git.card.redeployFailed', { message: err.message }),
            }),
        })
      }
    >
      {redeploy.isPending ? t('git.card.redeploying') : t('recent.deployAgain')}
    </Button>
  )
}

// ref: 93a5a2c5bedb

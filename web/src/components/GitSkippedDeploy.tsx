import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import { useCanDeploy } from '../hooks/useCanDeploy'
import { useTriggerBuild } from '../queries/builds'
import { useGitSource } from '../queries/gitSources'

// Builds and deploys a commit that the push filters skipped.
export function GitSkippedDeploy({
  appName,
  sha,
}: Readonly<{ appName: string; sha: string }>) {
  const { t } = useTranslation('gitBuild')
  const source = useGitSource(appName).data
  const canDeploy = useCanDeploy()
  const build = useTriggerBuild(appName)
  const [confirming, setConfirming] = useState(false)
  const short = sha.slice(0, 8)

  if (!source || !canDeploy) return null

  function deploy() {
    if (!source) return
    build.mutate(
      {
        repoUrl: source.repo_url,
        ref: sha,
        buildType: source.build_type,
        buildPath: source.build_path,
        baseDirectory: source.base_directory,
      },
      {
        onSuccess: (result) => {
          setConfirming(false)
          toast.add({
            title: result.waiting_for_node
              ? t('skippedDeploy.waiting', {
                  node: result.waiting_for_node.node,
                })
              : t('skippedDeploy.started', { sha: short }),
            type: 'success',
          })
        },
        onError: (error) => {
          setConfirming(false)
          toast.add({
            title: t('skippedDeploy.failed'),
            description: error.message,
            type: 'error',
          })
        },
      },
    )
  }

  return (
    <>
      {build.isSuccess ? (
        <Button
          size="sm"
          variant="outline"
          nativeButton={false}
          render={<Link to="/apps/$name/deploys" params={{ name: appName }} />}
        >
          {t('skippedDeploy.view')}
        </Button>
      ) : (
        <Button
          type="button"
          size="sm"
          variant="outline"
          aria-label={t('skippedDeploy.label', { sha: short })}
          disabled={build.isPending}
          onClick={() => {
            setConfirming(true)
          }}
        >
          {t('skippedDeploy.action')}
        </Button>
      )}
      <ConfirmDialog
        open={confirming}
        onOpenChange={setConfirming}
        title={t('skippedDeploy.title', { sha: short })}
        description={t('skippedDeploy.body', { app: appName })}
        confirmLabel={t('skippedDeploy.action')}
        pending={build.isPending}
        onConfirm={deploy}
      />
    </>
  )
}

// ref: 81e445fdea90

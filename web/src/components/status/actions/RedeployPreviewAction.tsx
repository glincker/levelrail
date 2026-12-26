import { Button } from '@/components/ui/button'
import { useAbilities } from '@/hooks/useAbilities'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { usePreviewRunAction } from '@/queries/previewRunControls'
import { usePreviewEnvironments } from '@/queries/previewEnvironments'
import { ActionError } from './shared'
import { useRefreshFeed } from './useRefreshFeed'
import type { FixActionProps } from './shared'

export function RedeployPreviewAction({ feed }: FixActionProps) {
  const app = feed.params?.app ?? ''
  const allowed = useAbilities().can('deploy') && app !== ''
  return allowed ? <RedeployFailed app={app} /> : null
}

function RedeployFailed({ app }: Readonly<{ app: string }>) {
  const t = useUntypedNamespaceT('previews')
  const previews = usePreviewEnvironments(app)
  const run = usePreviewRunAction(app)
  const refresh = useRefreshFeed()
  const failed = (previews.data ?? []).filter((p) => p.status === 'failed')
  if (failed.length === 0 && !run.isSuccess) return null
  const redeploy = async () => {
    try {
      // One at a time so the first refusal stops the rest and is shown.
      for (const p of failed) {
        await run.mutateAsync({ prNumber: p.pr_number, action: 'redeploy' })
      }
      refresh()
    } catch {
      // run.error carries it
    }
  }
  return (
    <>
      <Button
        size="sm"
        disabled={run.isPending || run.isSuccess}
        onClick={() => void redeploy()}
      >
        {t('run.redeploy')}
      </Button>
      {run.isSuccess && run.variables ? (
        <span role="status" className="text-xs text-muted-foreground">
          {t('run.redeploySuccess', { number: run.variables.prNumber })}
        </span>
      ) : null}
      <ActionError error={run.error} />
    </>
  )
}

// ref: 82e864c6b7b9

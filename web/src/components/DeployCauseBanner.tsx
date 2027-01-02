import { Link } from '@tanstack/react-router'
import { KeyGlassIcon, RefreshCwGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { useRedeployApp } from '../hooks/useRedeployApp'
import { useUntypedNamespaceT } from '../i18n/untypedNamespaceT'
import { recommendNextAction } from '../lib/deployNextAction'
import { useDeployDetail } from '../queries/deployDetail'
import type { DeployAttempt } from '../types/deployAttempt'

// Single-deploy endpoint only fields.
type CauseDetail = DeployAttempt & {
  registry_pull_denied?: boolean
  control_plane_cause?: string
}

/** Says when a failed deploy was not the code's fault: refused pull or platform cause. */
export function DeployCauseBanner({
  appName,
  attempt,
}: {
  appName: string
  attempt: DeployAttempt
}) {
  const t = useUntypedNamespaceT('connectSetup')
  const { data } = useDeployDetail(appName, attempt.id, true)
  const retry = useRedeployApp(appName, attempt.image, { rerunOf: attempt.id })
  const detail: CauseDetail | undefined = data
  const cause = detail?.control_plane_cause
  // The next-step box already offers the registry login for registry codes.
  const pull =
    detail?.registry_pull_denied === true &&
    recommendNextAction({
      stageKey: 'build',
      causeId: detail.failure?.code,
      hasLastGood: false,
    }) !== 'registry'
  if (!pull && !cause) {
    return null
  }
  return (
    <div
      role="status"
      data-testid="deploy-cause-banner"
      className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-tone-warning-border bg-tone-warning-soft px-3 py-2"
    >
      <p className="min-w-0 flex-1 text-sm break-words text-foreground">
        {pull ? t('deployCause.pull') : t('deployCause.platform', { cause })}
      </p>
      <div className="flex flex-wrap items-center gap-2">
        {pull ? (
          <Button
            variant="outline"
            size="sm"
            nativeButton={false}
            render={<Link to="/settings/registry-credentials" />}
          >
            <KeyGlassIcon size="1.4em" aria-hidden="true" />
            {t('deployCause.credentials')}
          </Button>
        ) : null}
        <Button
          type="button"
          size="sm"
          writeAction
          disabled={retry.isPending}
          onClick={retry.redeploy}
        >
          <RefreshCwGlassIcon size="1.4em" aria-hidden="true" />
          {t('deployCause.retry')}
        </Button>
      </div>
    </div>
  )
}

// ref: 542c9e0e639e

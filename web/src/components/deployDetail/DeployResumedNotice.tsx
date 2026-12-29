import { InfoGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { cn } from '@/lib/utils'
import { useTriggerDeploy } from '../../queries/deploys'
import { useRebuildApp } from '../../queries/rebuildApp'
import type { DeployAttempt } from '../../types/deployAttempt'
import { TONE } from '../kit/tone'
import { useDeployDetailT } from './useDeployDetailT'

// Prefixes of the reasons boot recovery records on an attempt.
const RESUMED = 'recovered: the control plane restarted'
const STOPPED = 'interrupted: the control plane restarted'

/** Says what a control plane restart left of this deploy, with Retry when nothing resumed it. */
export function DeployResumedNotice({
  appName,
  attempt,
  canRetry,
}: {
  appName: string
  attempt: DeployAttempt
  /** False once a newer deploy exists. */
  canRetry: boolean
}) {
  const resumed = attempt.reason?.startsWith(RESUMED) ?? false
  if (!resumed && !attempt.reason?.startsWith(STOPPED)) return null
  return (
    <Notice
      appName={appName}
      attempt={attempt}
      resumed={resumed}
      canRetry={canRetry}
    />
  )
}

function Notice({
  appName,
  attempt,
  resumed,
  canRetry,
}: {
  appName: string
  attempt: DeployAttempt
  resumed: boolean
  canRetry: boolean
}) {
  const { t } = useDeployDetailT()
  const redeploy = useTriggerDeploy(appName)
  const rebuild = useRebuildApp(appName)
  const tone = resumed ? 'info' : 'warning'
  const Icon = resumed ? InfoGlassIcon : TriangleAlertGlassIcon
  const key = resumed ? 'restart.resumed' : 'restart.stopped'

  const done = {
    onSuccess: () => {
      toast.add({ title: t('runActions.redeployStarted'), type: 'success' })
    },
    onError: (e: Error) =>
      toast.add({
        title: t('runActions.redeployFailed'),
        description: e.message,
        type: 'error',
      }),
  }
  // The image of an interrupted build may not exist, so its commit is built again.
  const retry = () => {
    if (attempt.commit_sha) {
      rebuild.mutate(
        { noCache: false, commit: attempt.commit_sha, rerunOf: attempt.id },
        done,
      )
      return
    }
    redeploy.mutate({ image: attempt.image, rerunOf: attempt.id }, done)
  }

  return (
    <section
      role="status"
      className={cn(
        'flex flex-wrap items-start gap-3 rounded-lg border p-4',
        TONE[tone].border,
        TONE[tone].soft,
      )}
    >
      <Icon
        className={cn('mt-0.5 size-5 shrink-0', TONE[tone].text)}
        aria-hidden="true"
      />
      <div className="min-w-0 flex-1 space-y-1">
        <p className="text-sm font-medium text-foreground">
          {t(`${key}.title`)}
        </p>
        <p className="text-sm text-muted-foreground">{t(`${key}.body`)}</p>
      </div>
      {!resumed && canRetry ? (
        <Button
          variant="outline"
          size="sm"
          disabled={redeploy.isPending || rebuild.isPending}
          onClick={retry}
        >
          {t('runActions.retry')}
        </Button>
      ) : null}
    </section>
  )
}

// ref: f1fad2c0055d

import { Link } from '@tanstack/react-router'
import type { DeployAttempt } from '../../types/deployAttempt'
import { failureStreak } from '../../lib/failureStreak'
import { releaseLabel } from '../../lib/releaseLabel'
import { useDeployDetailT } from './useDeployDetailT'

const LINK_CLASS =
  'underline underline-offset-2 hover:text-foreground focus-visible:outline-2 focus-visible:outline-offset-2'

/** Says when a failure is not new, and where the run of failures began. */
export function FailureStreak({
  appName,
  attempts,
  attempt,
}: {
  appName: string
  attempts: DeployAttempt[]
  attempt: DeployAttempt
}) {
  const { t } = useDeployDetailT()
  const streak = failureStreak(attempts, attempt)
  if (!streak) return null
  const { count, first, lastGood, sameCause } = streak
  return (
    <p className="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm text-muted-foreground">
      <span className="text-foreground">
        {t(sameCause ? 'streak.sameCause' : 'streak.failed', { total: count })}
      </span>
      {first.id !== attempt.id ? (
        <Link
          to="/apps/$name/deploys/$deployId/logs"
          params={{ name: appName, deployId: first.id }}
          className={LINK_CLASS}
        >
          {t('streak.first', { release: releaseLabel(first) })}
        </Link>
      ) : null}
      {lastGood ? (
        <Link
          to="/apps/$name/deploys/compare"
          params={{ name: appName }}
          search={{ from: lastGood.id, to: first.id }}
          className={LINK_CLASS}
        >
          {t('streak.compare')}
        </Link>
      ) : null}
    </p>
  )
}

// ref: a0d9f49da9d0

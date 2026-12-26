import { Link } from '@tanstack/react-router'
import { ArrowLeftGlassIcon, ArrowRightGlassIcon } from '@thesvg/ui-react'
import type { DeployAttempt } from '../../types/deployAttempt'
import { releaseLabel } from '../../lib/releaseLabel'
import { useDeployDetailT } from './useDeployDetailT'

const LINK =
  'inline-flex items-center gap-1.5 rounded text-muted-foreground hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring'

/** Steps to the deploy before or after this one; the history is newest first. */
export function DeployStepNav({
  appName,
  attempts,
  deployId,
}: Readonly<{
  appName: string
  attempts: DeployAttempt[]
  deployId: string
}>) {
  const { t } = useDeployDetailT()
  const at = attempts.findIndex((a) => a.id === deployId)
  if (at < 0) return null
  const older = attempts[at + 1]
  const newer = attempts[at - 1]
  if (!older && !newer) return null

  return (
    <nav
      aria-label={t('stepNav.label')}
      className="flex flex-wrap items-center justify-between gap-2 text-xs"
    >
      {older ? (
        <Link
          to="/apps/$name/deploys/$deployId/logs"
          params={{ name: appName, deployId: older.id }}
          className={LINK}
        >
          <ArrowLeftGlassIcon className="size-4" aria-hidden="true" />
          {t('stepNav.older', { ref: releaseLabel(older) })}
        </Link>
      ) : (
        <span />
      )}
      {newer ? (
        <Link
          to="/apps/$name/deploys/$deployId/logs"
          params={{ name: appName, deployId: newer.id }}
          className={LINK}
        >
          {t('stepNav.newer', { ref: releaseLabel(newer) })}
          <ArrowRightGlassIcon className="size-4" aria-hidden="true" />
        </Link>
      ) : null}
    </nav>
  )
}

// ref: c183085db825

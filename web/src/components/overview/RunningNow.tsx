import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { RelativeTime } from '@/components/kit'
import { LoadError } from '@/components/LoadError'
import { ApiError } from '../../lib/apiError'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { shortDigest } from '../../lib/imageDigest'
import { useAppContainers } from '../../queries/appContainers'
import { currentRunning } from '../../queries/currentReplicas'
import type { AppDetail } from '../../types/appDetail'
import type { DeployAttempt } from '../../types/deployAttempt'
import { imageTagOf } from './imageTag'
import { SHORT_SHA } from '../pages/overviewHelpers'

/** Commit, image and uptime of what is serving now; hidden without containers.
 * A failed load shows a retry, except 403 and 501 which stay hidden. */
export default function RunningNow({
  app,
  attempts,
}: Readonly<{
  app: AppDetail
  attempts: DeployAttempt[]
}>) {
  const { t } = useTranslation('appOverview')
  const { data, isError, error, refetch } = useAppContainers(app.name)
  const containers = data ?? []
  const running = currentRunning(containers)
  if (isError && !data) {
    const quiet =
      error instanceof ApiError &&
      (error.status === 403 || error.status === 501)
    return quiet ? null : (
      <LoadError
        title={t('runningNow.label')}
        error={error}
        onRetry={() => void refetch()}
      />
    )
  }
  if (running.length === 0) return null

  const live = attempts.find((a) => a.live)
  const tag = imageTagOf(app.image)
  const shortTag = /^[0-9a-f]{40}$/.test(tag) ? tag.slice(0, SHORT_SHA) : tag
  const digest = app.image_digest ?? live?.image_digest
  // Uptime of the longest running replica; ISO strings from one server sort by time.
  const since = running
    .flatMap((c) => (c.started_at ? [c.started_at] : []))
    .sort()[0]

  return (
    <p className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted-foreground">
      <span className="font-medium text-foreground">
        {t('runningNow.label')}
      </span>
      {live?.commit_sha ? (
        <Link
          to="/apps/$name/deploys/$deployId/logs"
          params={{ name: app.name, deployId: live.id }}
          className="font-mono font-medium text-foreground hover:underline focus-visible:underline"
        >
          {live.commit_sha.slice(0, SHORT_SHA)}
        </Link>
      ) : null}
      <TruncatedText
        as="span"
        text={digest ? `${shortTag} @ ${shortDigest(digest)}` : shortTag}
        className="max-w-64 font-mono"
      />
      {since ? (
        <span>
          {t('runningNow.since')} <RelativeTime at={since} live />
        </span>
      ) : null}
    </p>
  )
}

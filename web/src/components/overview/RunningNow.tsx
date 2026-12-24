import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { RelativeTime } from '@/components/kit'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { shortDigest } from '../../lib/imageDigest'
import { useAppContainers } from '../../queries/appContainers'
import type { AppDetail } from '../../types/appDetail'
import type { DeployAttempt } from '../../types/deployAttempt'
import { imageTagOf } from './imageTag'
import { SHORT_SHA } from '../pages/overviewHelpers'

const linkClass = 'font-medium hover:underline focus-visible:underline'

/** Commit, image, uptime and replica health of what is serving now; hidden without containers. */
export default function RunningNow({
  app,
  attempts,
}: Readonly<{
  app: AppDetail
  attempts: DeployAttempt[]
}>) {
  const { t } = useTranslation('appOverview')
  const containers = useAppContainers(app.name).data ?? []
  const running = containers.filter((c) => c.state === 'running')
  if (running.length === 0) return null

  const live = attempts.find((a) => a.live)
  const tag = imageTagOf(app.image)
  const shortTag = /^[0-9a-f]{40}$/.test(tag) ? tag.slice(0, SHORT_SHA) : tag
  const digest = app.image_digest ?? live?.image_digest
  // Uptime of the longest running replica; ISO strings from one server sort by time.
  const since = running
    .flatMap((c) => (c.started_at ? [c.started_at] : []))
    .sort()[0]
  const checked = running.filter((c) => c.health)
  const healthy = checked.filter((c) => c.health?.status === 'healthy').length
  const restarts = containers.reduce((n, c) => n + (c.restart_count ?? 0), 0)

  return (
    <section
      aria-label={t('runningNow.label')}
      className="flex flex-wrap items-center gap-x-4 gap-y-1 rounded-lg border border-border bg-card px-3 py-2 text-xs text-muted-foreground"
    >
      <h2 className="text-sm font-semibold text-foreground">
        {t('runningNow.label')}
      </h2>
      {live?.commit_sha ? (
        <Link
          to="/apps/$name/deploys/$deployId/logs"
          params={{ name: app.name, deployId: live.id }}
          className={`font-mono text-foreground ${linkClass}`}
        >
          {live.commit_sha.slice(0, SHORT_SHA)}
        </Link>
      ) : null}
      <TruncatedText
        as="span"
        text={digest ? `${shortTag} @ ${shortDigest(digest)}` : shortTag}
        className="max-w-64 truncate font-mono"
      />
      {since ? (
        <span>
          {t('runningNow.since')} <RelativeTime at={since} live />
        </span>
      ) : null}
      <span className="tabular-nums">
        {t('runningNow.replicas', {
          running: running.length,
          total: containers.length,
        })}
      </span>
      {checked.length > 0 ? (
        <Link
          to="/apps/$name/health"
          params={{ name: app.name }}
          className={`${linkClass} ${healthy === checked.length ? 'text-tone-success' : 'text-tone-warning'}`}
        >
          {t('runningNow.healthy', { healthy, total: checked.length })}
        </Link>
      ) : null}
      {restarts > 0 ? (
        <Link
          to="/apps/$name/logs"
          params={{ name: app.name }}
          className={`text-tone-warning ${linkClass}`}
        >
          {t('runningNow.restarts', { restarts })}
        </Link>
      ) : null}
    </section>
  )
}

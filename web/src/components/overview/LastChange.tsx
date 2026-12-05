import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { RelativeTime } from '@/components/kit'
import { buttonVariants } from '@/components/ui/button'
import { useDeployTimeline } from '../../queries/deployEvents'
import type { DeployAttempt } from '../../types/deployAttempt'
import type { AppFix } from './pickFix'

/** What changed last, who did it and when, plus the one fix when the app is broken. */
export function LastChange({
  appName,
  nodeId,
  latest,
  fix,
}: Readonly<{
  appName: string
  nodeId?: string
  latest?: DeployAttempt
  fix: AppFix | null
}>) {
  const { t } = useTranslation('appOverview')
  const timeline = useDeployTimeline(latest?.id ?? '')
  const actor =
    timeline.data?.trigger.actor ??
    latest?.author ??
    (timeline.isLoading ? undefined : t('summary.unknownActor'))
  const buttonClass = buttonVariants({ size: 'sm' })
  return (
    <div className="flex min-w-0 flex-1 basis-64 flex-wrap items-center justify-end gap-x-3 gap-y-1">
      <p className="min-w-0 flex-1 truncate text-xs text-muted-foreground">
        {latest ? (
          <>
            <span className="font-medium text-foreground">
              {t('summary.lastChange')}
            </span>{' '}
            {latest.commit_message?.split('\n')[0] ?? t('summary.noMessage')}
            {actor ? ` ${t('summary.by', { actor })}` : null}{' '}
            <RelativeTime at={latest.finished_at ?? latest.started_at} live />
          </>
        ) : (
          t('summary.none')
        )}
      </p>
      {fix === 'deployLog' && latest ? (
        <Link
          to="/apps/$name/deploys/$deployId/logs"
          params={{ name: appName, deployId: latest.id }}
          className={buttonClass}
        >
          {t('summary.fix.deployLog')}
        </Link>
      ) : null}
      {fix === 'node' && nodeId ? (
        <Link to="/nodes/$id" params={{ id: nodeId }} className={buttonClass}>
          {t('summary.fix.node')}
        </Link>
      ) : null}
      {fix === 'health' || (fix === 'node' && !nodeId) ? (
        <Link
          to="/apps/$name/health"
          params={{ name: appName }}
          className={buttonClass}
        >
          {t('summary.fix.health')}
        </Link>
      ) : null}
    </div>
  )
}

// ref: 41a3ab27aa7b

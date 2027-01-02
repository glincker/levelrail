import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { useAppAsleep } from '../queries/appSleep'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { useLogStream } from '../hooks/useLogStream'
import { useIsDemo } from '../hooks/useDemo'
import { DemoSampleLogs } from './demo/DemoSampleResults'
import { buildLiveLogStreamUrl } from '../queries/liveLogs'
import type { ReconcileCondition } from '../types/deploy'
import { ContainerExitBanner } from './ContainerExitBanner'
import { LogConnectionBadge } from './LogConnectionBadge'
import { LogTerminal } from './LogTerminal'

// Live-tailing terminal for one app's container output (GET
// /api/v1/apps/{name}/logs/stream). The stream's status event says whether
// the container runs; when it does not, the lines are its last output and
// the banner says how it stopped instead of a green "Live".

// Mirrors liveLogBackfillMaxLines in internal/api/live_logs.go.
const REPLAY_LINES = 200

type LineCountKey =
  'liveLogs.lineCount' | 'liveLogs.lastOutput' | 'liveLogs.waiting'

export function LiveLogViewer({
  appName,
  conditions,
}: {
  appName: string
  /** The app's reconcile conditions, so an empty tail with no status can
   *  still explain why nothing is running. */
  conditions?: ReconcileCondition[]
}) {
  const { t } = useTranslation('observability')
  const { t: tRows } = useTranslation('appRows')
  const isDemo = useIsDemo()
  const asleep = useAppAsleep(appName)
  const url = buildLiveLogStreamUrl(appName)
  const { lines, connectionState, isPaused, pause, resume, runStatus, retry } =
    useLogStream(url, { pauseWhenHidden: true })
  const stopped = runStatus !== null && !runStatus.running
  const problem =
    !stopped && lines.length === 0
      ? conditions?.find((c) => c.Status === 'False')
      : undefined

  // Nothing is running to stream from, so connecting and waiting copy would be misleading.
  const noContainer = problem !== undefined

  let countKey: LineCountKey = 'liveLogs.waiting'
  if (lines.length > 0) {
    countKey = stopped ? 'liveLogs.lastOutput' : 'liveLogs.lineCount'
  }

  return (
    <div className="flex h-full flex-col gap-2">
      <div className="flex flex-wrap items-center justify-between gap-3">
        {noContainer && lines.length === 0 ? (
          <span />
        ) : (
          <p className="text-xs text-muted-foreground">
            {t(countKey, { count: lines.length })}
          </p>
        )}
        {asleep ? (
          <Badge variant="muted">{tRows('status.asleep')}</Badge>
        ) : (
          <div className="flex items-center gap-2">
            {connectionState === 'error' && !stopped && !noContainer ? (
              <Button type="button" size="xs" variant="outline" onClick={retry}>
                {t('liveLogs.reconnect')}
              </Button>
            ) : null}
            <LogConnectionBadge
              state={connectionState}
              notRunning={stopped}
              noContainer={noContainer}
            />
          </div>
        )}
      </div>

      {lines.length >= REPLAY_LINES ? (
        <p className="text-xs text-muted-foreground">
          {t('liveLogs.replayNote', { count: REPLAY_LINES })}{' '}
          <Link
            to="/apps/$name/logs"
            params={{ name: appName }}
            search={{ tab: 'search' }}
            className="text-primary underline underline-offset-2"
          >
            {t('liveLogs.searchOlder')}
          </Link>
        </p>
      ) : null}

      {runStatus && !runStatus.running ? (
        <ContainerExitBanner
          exitCode={runStatus.exit_code}
          oomKilled={runStatus.oom_killed}
          finishedAt={runStatus.finished_at}
          message={runStatus.message}
          reason={runStatus.reason}
          showHint
        />
      ) : null}

      {problem ? (
        <div className="flex items-start gap-2.5 rounded-xl border border-tone-warning-border bg-tone-warning-soft p-3 text-tone-warning">
          <TriangleAlertGlassIcon
            className="mt-0.5 size-6 shrink-0 text-tone-warning"
            aria-hidden="true"
          />
          <div className="min-w-0 flex-1 text-sm">
            <p className="font-medium">
              {t('liveLogs.noContainer', { reason: problem.Reason })}
            </p>
            {problem.Message ? (
              <p className="mt-0.5 text-foreground">{problem.Message}</p>
            ) : null}
            <Link
              to="/apps/$name/deploys"
              params={{ name: appName }}
              className="mt-1.5 inline-block underline underline-offset-2"
            >
              {t('liveLogs.viewDeploys')}
            </Link>
          </div>
        </div>
      ) : null}

      {lines.length === 0 && stopped && !problem ? (
        <p className="text-sm text-muted-foreground">
          {tRows('logs.noContainer')}{' '}
          <Link
            to="/apps/$name/deploys"
            params={{ name: appName }}
            className="text-primary underline underline-offset-2"
          >
            {tRows('logs.deploy')}
          </Link>
        </p>
      ) : null}

      {isDemo && lines.length === 0 ? <DemoSampleLogs /> : null}
      <LogTerminal
        resourceName={appName}
        lines={lines}
        isPaused={isPaused}
        pause={pause}
        resume={resume}
        heightClassName="h-[65vh]"
      />
    </div>
  )
}

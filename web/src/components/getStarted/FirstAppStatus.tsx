import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  CircleAlertGlassIcon,
  CircleCheckGlassIcon,
  ExternalLinkGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { DomainStepper } from '../domains/DomainStepper'
import type { AppListEntry } from '../../types/appDetail'
import { useAppNetwork } from '../../queries/appNetwork'
import { useAppUrls } from '../../queries/appUrls'
import { httpsStatusQueryOptions } from '../../queries/httpsStatus'
import { useIsRoot } from '../../hooks/useIsRoot'
import { useDiagnosis } from '../../queries/diagnosis'
import {
  APP_POLL_INTERVAL_MS,
  SAMPLE_APP,
  firstAppAddress,
} from '../../lib/firstApp'
import { deployAttemptsQueryOptions } from '../../queries/deployAttempts'
import { useGitSource } from '../../queries/gitSources'
import { useRebuildApp } from '../../queries/rebuildApp'
import { useRedeployApp } from '../../hooks/useRedeployApp'
import { isUnknownFailure } from '../../lib/failureActions'
import { DeployFailureActions } from '../DeployFailureActions'
import { DiagnosisFixes } from '../DiagnosisFixes'
import { toast } from '@/components/ui/toast'
import type { AppPhase } from '../../lib/firstApp'
import { LevelrailLoader } from '@/components/ui/levelrail-loader'
import { useDomainUrl } from '../overview/useAppUrl'
import { statusText } from '../../lib/statusText'

/** FirstAppStatus renders the tracked app's deploy progress, its live URL, or its diagnosis. */
export function FirstAppStatus({
  app,
  phase,
  onDone,
}: {
  app: AppListEntry
  phase: AppPhase
  onDone?: () => void
}) {
  const { t } = useTranslation('getStarted')
  useTranslation('statusText', { useSuspense: false })
  const { data: network } = useAppNetwork(app.name)
  const { data: urls } = useAppUrls(app.name)
  const isRoot = useIsRoot()
  const { data: https } = useQuery({
    ...httpsStatusQueryOptions(),
    enabled: isRoot,
    retry: false,
  })
  const toUrl = useDomainUrl()
  const address = firstAppAddress(
    app,
    network,
    urls,
    window.location.hostname,
    https?.state === 'issued',
    toUrl,
  )
  const url = address?.url
  // On the dashboard the card itself is the destination, so the shortcut would be a no-op link.
  const onDashboard = window.location.pathname === '/'
  // The server's deploy outcome also fails a crash-looping app whose status
  // summary still reads as starting.
  const { data: attempts } = useQuery({
    ...deployAttemptsQueryOptions(app.name),
    enabled: phase !== 'live' && phase !== 'none',
    refetchInterval: APP_POLL_INTERVAL_MS,
  })
  const newest = attempts?.[0]
  const waitReason =
    newest?.status === 'queued' || newest?.status === 'held'
      ? newest.wait_reason
      : undefined
  const failed =
    phase === 'failed' || (phase !== 'live' && newest?.outcome === 'failed')
  const failure = attempts?.find((a) => a.failure)?.failure
  // Keyed by attempt, so a retry that fails again can be retried again.
  const attempt = newest?.id ?? ''
  const [retriedAttempt, setRetriedAttempt] = useState<string | null>(null)
  const retried = retriedAttempt === attempt
  const [showDomain, setShowDomain] = useState(false)
  const deployId = failure?.deploy_id ?? newest?.id
  const image =
    app.name === SAMPLE_APP.name ? SAMPLE_APP.image : (newest?.image ?? '')
  const redeploy = useRedeployApp(app.name, image, {
    rerunOf: deployId,
    onSuccess: () => setRetriedAttempt(attempt),
  })
  const rebuild = useRebuildApp(app.name)
  const { data: gitSource } = useGitSource(app.name)
  // A git app may have no image to redeploy after a failed build, so it rebuilds.
  const retry = () => {
    if (!gitSource) {
      redeploy.redeploy()
      return
    }
    rebuild.mutate(
      { noCache: false, rerunOf: deployId },
      {
        onSuccess: () => setRetriedAttempt(attempt),
        onError: (error) => toast.add({ title: error.message, type: 'error' }),
      },
    )
  }
  const { data: diagnosis, isLoading: diagnosing } = useDiagnosis(
    app.name,
    undefined,
    failed,
  )

  // The live address pill already opens the app, so the extra Open button only shows without one.
  const showOpenApp = phase !== 'live' || !url
  const appLinks = (
    <div className="flex flex-wrap gap-2">
      {showOpenApp ? (
        <Button
          size="sm"
          className="max-sm:min-h-11"
          variant="outline"
          render={<Link to="/apps/$name" params={{ name: app.name }} />}
        >
          {t('first.status.openApp')}
        </Button>
      ) : null}
      <Button
        size="sm"
        className="max-sm:min-h-11"
        variant="outline"
        render={<Link to="/apps/$name/logs" params={{ name: app.name }} />}
      >
        {t('first.status.viewLogs')}
      </Button>
      {phase !== 'live' && deployId ? (
        <Button
          size="sm"
          className="max-sm:min-h-11"
          variant="outline"
          render={
            <Link
              to="/apps/$name/deploys/$deployId/logs"
              params={{ name: app.name, deployId }}
            />
          }
        >
          {t('first.status.viewDeployLog')}
        </Button>
      ) : null}
      {phase === 'live' ? (
        <Button
          size="sm"
          className="max-sm:min-h-11"
          variant="outline"
          aria-expanded={showDomain}
          onClick={() => {
            setShowDomain((v) => !v)
          }}
        >
          {t('first.status.goLive')}
        </Button>
      ) : null}
    </div>
  )

  if (phase === 'live') {
    return (
      <div className="space-y-3 rounded-xl border border-tone-success-border bg-tone-success-soft p-4">
        <p className="flex items-center gap-2 text-sm text-foreground">
          <CircleCheckGlassIcon
            aria-hidden="true"
            className="size-6 shrink-0 text-tone-success"
          />
          {t('first.status.liveDetail', { name: app.name })}
        </p>
        {url ? (
          <Button
            size="sm"
            className="h-auto min-h-8 max-w-full py-1.5 text-left wrap-anywhere whitespace-normal max-sm:min-h-11"
            render={<a href={url} target="_blank" rel="noreferrer" />}
            nativeButton={false}
          >
            {url}
            <ExternalLinkGlassIcon size="1.4em" />
          </Button>
        ) : (
          <p className="text-xs text-muted-foreground">
            {t('first.status.noAddress')}
          </p>
        )}
        {address?.certWarning ? (
          <p className="text-xs text-muted-foreground">
            {t('first.status.certNote')}
          </p>
        ) : null}
        {showDomain ? <DomainStepper appName={app.name} /> : null}
        <div className="flex flex-wrap gap-2">
          {appLinks}
          {onDone && !onDashboard ? (
            <Button
              size="sm"
              className="max-sm:min-h-11"
              variant="ghost"
              onClick={onDone}
            >
              {t('first.status.done')}
            </Button>
          ) : null}
        </div>
      </div>
    )
  }

  if (failed) {
    return (
      <div className="space-y-3 rounded-lg border border-destructive/40 p-4">
        <p className="flex items-center gap-2 text-sm font-semibold text-foreground">
          <CircleAlertGlassIcon className="size-6 text-destructive" />
          {t('first.status.failed', { name: app.name })}
        </p>
        {failure ? (
          <div className="space-y-1 text-sm">
            <p className="text-foreground">{failure.cause}</p>
            {failure.suggested_fix ? (
              <p className="text-muted-foreground">{failure.suggested_fix}</p>
            ) : null}
          </div>
        ) : null}
        {!failure && newest?.outcome_reason ? (
          <p className="text-sm text-foreground">{newest.outcome_reason}</p>
        ) : null}
        {diagnosing && !failure ? (
          <p className="text-xs text-muted-foreground">
            {t('first.status.diagnosing')}
          </p>
        ) : null}
        {diagnosis && !failure ? (
          <div className="space-y-1.5 text-sm">
            <p className="text-foreground">{diagnosis.explanation}</p>
            {diagnosis.suggestion ? (
              <p className="text-muted-foreground">{diagnosis.suggestion}</p>
            ) : null}
            {diagnosis.matched_signals.slice(0, 3).map((s) => (
              <pre
                key={`${s.source}:${s.excerpt}`}
                className="overflow-x-auto rounded-md bg-muted/50 p-2 text-xs whitespace-pre-wrap"
              >
                {s.excerpt}
              </pre>
            ))}
          </div>
        ) : null}
        {failure ? (
          <DeployFailureActions
            failure={failure}
            appName={app.name}
            // An unknown code would add a second Retry beside the one below.
            image={
              isUnknownFailure(failure.code) ? undefined : image || undefined
            }
          />
        ) : null}
        <DiagnosisFixes appName={app.name} deployId={deployId} />
        <div className="flex flex-wrap gap-2">
          {image || gitSource ? (
            <Button
              size="sm"
              className="max-sm:min-h-11"
              disabled={redeploy.isPending || rebuild.isPending || retried}
              onClick={retry}
            >
              {t('first.status.retry')}
            </Button>
          ) : null}
          {appLinks}
          {onDone && !onDashboard ? (
            <Button
              size="sm"
              className="max-sm:min-h-11"
              variant="ghost"
              onClick={onDone}
            >
              {t('first.status.done')}
            </Button>
          ) : null}
        </div>
      </div>
    )
  }

  return (
    <div className="space-y-3 rounded-lg border border-border p-4">
      <p className="flex items-center gap-2 text-sm font-semibold text-foreground">
        <LevelrailLoader size="row" className="text-primary" decorative />
        {t('first.status.deploying', { name: app.name })}
      </p>
      <p className="text-sm text-muted-foreground">
        {t('first.status.deployingDetail', {
          status: statusText(app.status.label),
        })}
      </p>
      {waitReason ? (
        <p role="status" className="text-sm text-foreground">
          {waitReason}
        </p>
      ) : null}
      {phase === 'deploying' && !waitReason ? (
        <p className="text-xs text-muted-foreground">
          {t('first.status.expectedWait')}
        </p>
      ) : null}
      {phase === 'slow' && !waitReason ? (
        <p className="text-xs text-muted-foreground">
          {t('first.status.slow')}
        </p>
      ) : null}
      {appLinks}
    </div>
  )
}

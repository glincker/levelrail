import { copyText } from '@/lib/clipboard'
import { Display } from '@/components/ui/typography'
import { lazy, Suspense, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import {
  ArrowLeftGlassIcon,
  CheckGlassIcon,
  CopyGlassIcon,
  ExternalLinkGlassIcon,
  GitCompareGlassIcon,
} from '@thesvg/ui-react'
import type { DeployAttempt } from '../types/deployAttempt'
import { DEPLOY_ATTEMPT_SOURCE_LABEL } from '../lib/deployAttemptPresentation'
import { commitSubject, imageTag } from '../lib/deploymentPresentation'
import { formatDurationMs } from '../lib/deployDuration'
import { deployPace } from '../lib/deployPace'
import type { DeployOutcome, RailStageId, RailStatus } from '../lib/deployRail'
import { RelativeTime, StatusPill } from './kit'
import { DeployRunActions } from './deployDetail/DeployRunActions'
import { RailStatusIcon } from './deployDetail/rail/RailStatusIcon'
import { useDeployDetailT } from './deployDetail/useDeployDetailT'
import { DeployReceiptButton } from './deploy/DeployReceiptButton'
import { DeployImageSizeLine } from './deploy/DeployImageSizeLine'
import { Button } from '@/components/ui/button'
import { useDomainUrl } from './overview/useAppUrl'
import { appDetailQueryOptions } from '../queries/apps'
import { RunnerChip } from './buildRunners/RunnerChip'
import { BuildRecordLine } from './buildRunners/BuildRecordLine'
import { ImageBloatNote } from './builds/ImageBloatNote'
import type { BuildRunnerInfo } from '../queries/buildRunners'
import { TruncatedText } from '@/components/ui/TruncatedText'

const BuildLogDiff = lazy(() => import('./builds/BuildLogDiff'))

const OUTCOME_STATUS: Record<DeployOutcome, RailStatus> = {
  deploying: 'running',
  live: 'done',
  published: 'done',
  deployed: 'done',
  built: 'done',
  failed: 'failed',
  canceled: 'canceled',
  superseded: 'skipped',
  queued: 'pending',
  held: 'warning',
  approval: 'warning',
}

const TIMED: ReadonlySet<DeployOutcome> = new Set([
  'live',
  'published',
  'deployed',
])

export function DeployHeader({
  appName,
  attempt,
  outcome,
  failedStage = null,
  totalMs = null,
  size = null,
  domain,
  branch,
  isLive,
  previousGood,
  lastGood,
  build,
}: {
  appName: string
  attempt: DeployAttempt
  outcome: DeployOutcome
  failedStage?: RailStageId | null
  totalMs?: number | null
  /** Image size as reported by the inspect step. */
  size?: string | null
  domain?: string
  branch?: string
  isLive: boolean
  /** Newest earlier successful deploy with a different image. */
  previousGood?: DeployAttempt
  /** Newest earlier successful deploy, the yardstick for duration. */
  lastGood?: DeployAttempt
  /** Build row fields for the runner badge and queue wait; absent shows nothing. */
  build?: BuildRunnerInfo | null
}) {
  const { t } = useDeployDetailT()
  const [copied, setCopied] = useState(false)
  const domainUrl = useDomainUrl(Boolean(domain))
  // The parked release is the one the live deploy's rollback goes back to.
  const app = useQuery({
    ...appDetailQueryOptions(appName),
    enabled: isLive,
  })
  const undoReady = isLive && app.data?.instant_undo?.ready === true
  const branchName = attempt.branch || branch
  const sha = attempt.commit_sha?.slice(0, 7)
  const duration = totalMs === null ? null : formatDurationMs(totalMs)
  const who =
    attempt.author ||
    (attempt.source ? DEPLOY_ATTEMPT_SOURCE_LABEL[attempt.source] : null)
  const succeeded = TIMED.has(outcome)
  const pace = deployPace(attempt, lastGood)
  const result =
    outcome === 'failed' && failedStage
      ? t('deployRail.result.failedAt', {
          stage: t(`trace.group.${failedStage}`),
        })
      : TIMED.has(outcome) && duration
        ? t(`deployRail.result.${outcome}In`, { time: duration })
        : t(`deployRail.result.${outcome}`)

  const copyId = () => {
    void copyText(attempt.id, () => {
      setCopied(true)
      window.setTimeout(() => {
        setCopied(false)
      }, 1500)
    })
  }

  return (
    <header className="space-y-2">
      <Link
        to="/apps/$name/deploys"
        params={{ name: appName }}
        className="inline-flex items-center gap-1.5 text-xs text-muted-foreground hover:text-foreground"
      >
        <ArrowLeftGlassIcon className="size-5" aria-hidden="true" />
        {t('deployRail.allDeploys')}
      </Link>

      <div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2">
        <div className="flex min-w-0 flex-wrap items-center gap-2.5">
          <RailStatusIcon status={OUTCOME_STATUS[outcome]} className="size-7" />
          <div role="status">
            <Display as="h1" size="page">
              {result}
            </Display>
          </div>
          {outcome === 'deploying' && duration ? (
            <span className="text-sm text-muted-foreground tabular-nums">
              {duration}
            </span>
          ) : null}
          {isLive ? (
            <StatusPill tone="success" label={t('page.currentChip')} />
          ) : null}
          {attempt.chain_position && attempt.chain_position > 1 ? (
            <StatusPill
              tone="neutral"
              label={t('chain.position', {
                position: attempt.chain_position,
              })}
            />
          ) : null}
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <DeployRunActions
            appName={appName}
            attempt={attempt}
            isLive={isLive}
            previousGood={previousGood}
          />
          {undoReady ? (
            <StatusPill
              tone="success"
              label={t('deployRail.instantUndoReady')}
            />
          ) : null}
          {domain && succeeded ? (
            <Button
              size="sm"
              nativeButton={false}
              render={
                <a href={domainUrl(domain)} target="_blank" rel="noreferrer" />
              }
            >
              <ExternalLinkGlassIcon
                className="size-5"
                data-icon="inline-start"
              />
              {t('deployRail.open')}
            </Button>
          ) : null}
        </div>
      </div>

      {pace ? (
        <p
          className={
            pace.kind === 'slower'
              ? 'text-sm text-tone-warning'
              : 'text-sm text-muted-foreground'
          }
        >
          {t(`deployRail.pace.${pace.kind}`, {
            diff: formatDurationMs(pace.diffMs) ?? '',
            last: formatDurationMs(pace.lastMs) ?? '',
          })}
        </p>
      ) : null}

      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 text-sm text-muted-foreground">
          <Link
            to="/apps/$name/overview"
            params={{ name: appName }}
            className="font-medium text-foreground hover:underline"
          >
            {appName}
          </Link>
          <span className="font-mono break-all" title={attempt.image}>
            {imageTag(attempt.image.split('@')[0] ?? attempt.image)}
          </span>
          {size ? <span>{size}</span> : null}
          {who ? <span>{who}</span> : null}
          <RelativeTime at={attempt.started_at} live />
          {branchName ? (
            <span className="font-mono break-all">{branchName}</span>
          ) : null}
          {sha ? (
            <span className="font-mono" title={attempt.commit_sha}>
              {sha}
            </span>
          ) : null}
          {attempt.commit_message ? (
            <TruncatedText
              as="span"
              text={commitSubject(attempt.commit_message)}
              className="max-w-full truncate text-foreground"
            />
          ) : null}
          <RunnerChip info={build} />
          <ImageBloatNote bloat={build?.image_bloat} />
        </p>
        <div className="flex flex-wrap items-center gap-1">
          <Button
            variant="ghost"
            size="sm"
            nativeButton={false}
            render={
              <Link
                to="/apps/$name/deploys/compare"
                params={{ name: appName }}
                search={{ from: attempt.id }}
              />
            }
          >
            <GitCompareGlassIcon className="size-5" data-icon="inline-start" />
            {t('deployRail.compare')}
          </Button>
          <DeployReceiptButton appName={appName} deployId={attempt.id} />
          <Button variant="ghost" size="sm" onClick={copyId}>
            {copied ? (
              <CheckGlassIcon className="size-5" data-icon="inline-start" />
            ) : (
              <CopyGlassIcon className="size-5" data-icon="inline-start" />
            )}
            {t(copied ? 'runActions.copied' : 'deployRail.copyId')}
          </Button>
        </div>
      </div>
      {attempt.status === 'succeeded' ? (
        <DeployImageSizeLine appName={appName} deployId={attempt.id} />
      ) : null}
      {build && attempt.status === 'failed' ? (
        <Suspense fallback={null}>
          <BuildLogDiff appName={appName} buildId={attempt.id} />
        </Suspense>
      ) : null}
      {build ? (
        <BuildRecordLine deployId={attempt.id} runnerName={build.runner_name} />
      ) : null}
    </header>
  )
}

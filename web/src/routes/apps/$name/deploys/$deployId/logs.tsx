import { useTranslation } from 'react-i18next'
import { lazy, Suspense, useEffect, useState } from 'react'
import { createFileRoute, Link } from '@tanstack/react-router'
import { useLogStream } from '../../../../../hooks/useLogStream'
import { useDeployStepStream } from '../../../../../hooks/useDeployStepStream'
import { useNowTick } from '../../../../../hooks/useNowTick'
import {
  buildDeployLogStreamUrl,
  deployLogDownloadURL,
} from '../../../../../queries/deployLogs'
import { buildDeployStepStreamUrl } from '../../../../../queries/deploySteps'
import {
  deployAttemptsQueryOptions,
  useDeployAttempts,
} from '../../../../../queries/deployAttempts'
import { useDeployProgress } from '../../../../../hooks/useDeployProgress'
import { useApp } from '../../../../../queries/apps'
import { useBuildRunnerInfo } from '../../../../../queries/buildRunners'
import { useGitSource } from '../../../../../queries/gitSources'
import { useIsStaticSite } from '../../../../../queries/staticSites'
import {
  computeDeployStages,
  isPostDeployFailure,
  computeRolloutSubStages,
  settleRolloutSubStages,
} from '../../../../../lib/deployStages'
import { deriveDeployState } from '../../../../../lib/deployState'
import { summarizeAppStatus } from '../../../../../lib/appStatus'
import {
  buildDeployRail,
  defaultRailStage,
  imageSizeFromSteps,
  isTraceLine,
} from '../../../../../lib/deployRail'
import { findLastGoodAttempt } from '../../../../../lib/deployFailureSummary'
import { Breadcrumbs } from '../../../../../components/Breadcrumbs'
import { LogTerminal } from '../../../../../components/LogTerminal'
import { DeployHeader } from '../../../../../components/DeployHeader'
import { DeployStepNav } from '../../../../../components/deployDetail/DeployStepNav'
import { DeployExitCard } from '../../../../../components/DeployExitCard'
import { DeployCauseBanner } from '../../../../../components/DeployCauseBanner'
import { CacheWarningNote } from '../../../../../components/CacheWarningNote'
import { DeployNewErrorTypes } from '../../../../../components/DeployNewErrorTypes'
import { ApiChangesCard } from '../../../../../components/deployChanges/ApiChangesCard'
import { PageCheckCard } from '../../../../../components/deployChanges/PageCheckCard'
import { DeployImpactCard } from '../../../../../components/deployChanges/DeployImpactCard'
import { SlowRoutesCard } from '../../../../../components/deployChanges/SlowRoutesCard'
import { DeployQuickLinks } from '../../../../../components/DeployQuickLinks'
import { SecretScanSection } from '../../../../../components/SecretScanSection'
import { useProbeAttempts } from '../../../../../queries/probeAttempts'
import { DeployExplainPanel } from '../../../../../components/deployDetail/DeployExplainPanel'
import { DeployAISummaryPanel } from '../../../../../components/deployDetail/DeployAISummaryPanel'
import { DeployLiveStatus } from '../../../../../components/deployDetail/DeployLiveStatus'
import { StreamDropBanner } from '../../../../../components/deployDetail/StreamDropBanner'
import { DeployPhases } from '../../../../../components/deployDetail/DeployPhases'
import { DeployMoreSections } from '../../../../../components/deployDetail/DeployMoreSections'
import { buildTimelineRows } from '../../../../../components/deployDetail/timelineRows'
import { RunDiagnosis } from '../../../../../components/deployDetail/RunDiagnosis'
import { FailureStreak } from '../../../../../components/deployDetail/FailureStreak'
import { NotifyWhenDone } from '../../../../../components/deployDetail/NotifyWhenDone'
import { DeployResumedNotice } from '../../../../../components/deployDetail/DeployResumedNotice'
import { LazyRepairPanel } from '../../../../../components/deployDetail/LazyRepairPanel'
import { useDeployDetailT } from '../../../../../components/deployDetail/useDeployDetailT'
import { StageRail } from '../../../../../components/deployDetail/rail/StageRail'
import {
  RAIL_PANEL_ID,
  type RailSelection,
} from '../../../../../components/deployDetail/rail/railIds'
import { StagePane } from '../../../../../components/deployDetail/rail/StagePane'
import {
  useBuildStages,
  useRefetchOnBuildSteps,
} from '../../../../../components/buildStages/useBuildStages'
import {
  useRunLiveFeedback,
  type RunLiveState,
} from '../../../../../hooks/useRunLiveFeedback'
import { isLogHash, scrollBehavior } from '../../../../../lib/runSections'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'

// Split out: only a failed or unusual deploy needs these cards.
const DeployFailureSummaryCard = lazy(() =>
  import('../../../../../components/DeployFailureSummaryCard').then((m) => ({
    default: m.DeployFailureSummaryCard,
  })),
)
const DeployStatusCard = lazy(() =>
  import('../../../../../components/deployDetail/DeployStatusCard').then(
    (m) => ({ default: m.DeployStatusCard }),
  ),
)

const DeployLiveUrl = lazy(
  () => import('../../../../../components/deployDetail/DeployLiveUrl'),
)

// Sources whose deploy pulls an image as is: no build runs.
const IMAGE_ONLY_SOURCES: ReadonlySet<string> = new Set([
  'image',
  'compose',
  'promote',
  'clone',
  'auto_rollback',
])

const TERMINAL_STATUSES: ReadonlySet<string> = new Set([
  'succeeded',
  'failed',
  'superseded',
  'canceled',
])

// Rollouts longer than this are flagged as stuck; env-tunable per deployment.
const STUCK_AFTER_MS =
  Number(import.meta.env.VITE_DEPLOY_STUCK_AFTER_SECONDS ?? 120) * 1000

// Keep the stream open briefly after a terminal status so the last lines land.
const CLOSE_GRACE_MS = 5000

// The deploy page: the result first, then a stage rail beside that stage's
// steps and log. Route-level code split so the shell never ships the SSE hooks.
export const Route = createFileRoute('/apps/$name/deploys/$deployId/logs')({
  loader: ({ context: { queryClient }, params: { name } }) =>
    queryClient.ensureQueryData(deployAttemptsQueryOptions(name)),
  component: DeployLogsPage,
  pendingComponent: DeployLogsSkeleton,
})

function DeployLogsPage() {
  useTranslation('buildAdvice', { useSuspense: false })
  const { t } = useDeployDetailT()
  const { name, deployId } = Route.useParams()
  const { attempts, conditions } = useDeployProgress(name)
  const { isFetching: attemptsFetching } = useDeployAttempts(name)
  const attempt = attempts.find((a) => a.id === deployId)
  const attemptFinished =
    attempt !== undefined && TERMINAL_STATUSES.has(attempt.status)

  const { steps } = useDeployStepStream(
    buildDeployStepStreamUrl(name, deployId),
  )
  const { data: app } = useApp(name)
  const { data: gitSource } = useGitSource(name)
  const isStaticSite = useIsStaticSite(name)
  const { data: buildRow } = useBuildRunnerInfo(
    deployId,
    attempt?.status === 'running' || attempt?.status === 'queued',
  )
  const { data: probeAttempts } = useProbeAttempts(
    name,
    deployId,
    attempt?.status === 'running',
  )
  const { data: stageData } = useBuildStages(name, deployId)
  useRefetchOnBuildSteps(name, deployId, steps)
  // An image deploy finishes its attempt before the rollout does.
  const rolling =
    steps.some((s) => s.status === 'running') &&
    !steps.some((s) => s.step === 'deploy_summary')
  const nowMs = useNowTick(
    (attempt !== undefined && !attemptFinished) ||
      attempt?.status === 'succeeded',
  )

  // Close the stream only after a short grace so the final lines still land.
  const [graceOver, setGraceOver] = useState(false)
  const settled = attemptFinished && !rolling
  useEffect(() => {
    if (!settled) return
    const id = window.setTimeout(() => {
      setGraceOver(true)
    }, CLOSE_GRACE_MS)
    return () => {
      window.clearTimeout(id)
    }
  }, [settled])

  const {
    lines,
    connectionState,
    isPaused,
    pause,
    resume,
    transport,
    lastEventAt,
    retryAt,
    retry,
    switchToPolling,
  } = useLogStream(buildDeployLogStreamUrl(name, deployId), {
    closed: settled && graceOver,
    pollUrl: deployLogDownloadURL(name, deployId),
  })

  const liveState: RunLiveState =
    attempt?.status === 'running' || attempt?.status === 'queued'
      ? 'running'
      : attempt?.status === 'failed'
        ? 'failed'
        : attempt?.status === 'succeeded'
          ? 'done'
          : 'idle'
  useRunLiveFeedback(liveState, {
    running: t('run.titleRunning'),
    failed: t('run.titleFailed'),
    doneToast: t('run.doneToast'),
    failedToast: t('run.failedToast'),
    subject: name,
  })

  const [picked, setPicked] = useState<RailSelection | null>(() =>
    isLogHash(window.location.hash) ? 'raw' : null,
  )

  if (!attempt) {
    // A just-started deploy can be missing from the cached list while it refetches.
    if (attemptsFetching) return <DeployLogsSkeleton />
    return (
      <div className="flex min-h-0 flex-1 flex-col gap-3">
        <Breadcrumbs
          projectId={app.project_id}
          environmentId={app.environment_id}
          appName={name}
          page="Deploy"
        />
        <div className="flex flex-wrap items-center justify-between gap-2">
          <p className="text-sm text-muted-foreground">
            {t('page.notInHistory')}
          </p>
          <Button
            size="sm"
            render={<Link to="/apps/$name/deploys" params={{ name }} />}
            nativeButton={false}
          >
            {t('deployRail.allDeploys')}
          </Button>
        </div>
        {lines.length > 0 ? (
          <LogTerminal
            resourceName={name}
            lines={lines}
            isPaused={isPaused}
            pause={pause}
            resume={resume}
            heightClassName="h-[50vh]"
          />
        ) : null}
      </div>
    )
  }

  const noBuildStep =
    attempt.source !== undefined && IMAGE_ONLY_SOURCES.has(attempt.source)
  const isLatestAttempt = attempts[0]?.id === deployId
  const stages = computeDeployStages(attempt, conditions, isLatestAttempt)
  const rawSubStages = computeRolloutSubStages(
    attempt,
    conditions,
    isLatestAttempt,
  )
  const isStatic =
    isStaticSite ||
    gitSource?.build_type === 'static' ||
    /static/i.test(attempt.detected_framework ?? '')
  const state = deriveDeployState({
    attempt,
    stages,
    conditions,
    isLatestAttempt,
    isStatic,
    appStatusLabel: summarizeAppStatus(conditions).label,
    nowMs,
    stuckAfterMs: STUCK_AFTER_MS,
  })
  const rows = buildTimelineRows(
    stages[0],
    state.phase === 'live'
      ? settleRolloutSubStages(rawSubStages)
      : rawSubStages,
    state,
    attempt.finished_at,
  )
  const rail = buildDeployRail({
    steps,
    buildStages: stageData?.stages ?? [],
    phase: state.phase,
    isStatic,
    isLatestAttempt,
    postDeploy: isPostDeployFailure(attempt),
    hasBuildOutput: !noBuildStep && lines.some((l) => !isTraceLine(l.line)),
    startedAt: attempt.started_at,
    finishedAt: attempt.finished_at,
    nowMs,
  })
  const selected: RailSelection = picked ?? defaultRailStage(rail) ?? 'raw'
  const finished = attemptFinished && rail.outcome !== 'deploying'
  const failed = rail.outcome === 'failed'
  const lastGood = findLastGoodAttempt(attempts, attempt)
  const services = new Set(steps.map((s) => s.service).filter(Boolean))

  // An image deploy that failed has no failed build or rollout stage of its
  // own, which would hide the error and its fixes.
  const failureStages = stages.some((s) => s.status === 'failed')
    ? stages
    : [
        stages[0],
        {
          ...stages[1],
          status: 'failed' as const,
          detail: attempt.outcome_reason ?? attempt.error,
        },
      ]

  const showRawLog = () => {
    setPicked('raw')
    const el = document.getElementById(RAIL_PANEL_ID)
    el?.scrollIntoView({ behavior: scrollBehavior(), block: 'start' })
    el?.focus({ preventScroll: true })
  }

  // The header already states a plain success or progress; the card adds only what it cannot,
  // such as the smoke result of a live deploy.
  const needsStatusCard =
    state.phase === 'rollout_failed' ||
    state.stuck ||
    (state.phase === 'live' &&
      (!state.isStatic || Boolean(state.disagreement))) ||
    ['queued', 'held', 'approval', 'canceled', 'superseded'].includes(
      rail.outcome,
    )
  const statusCard = needsStatusCard ? (
    <Suspense fallback={<Skeleton className="h-24 w-full rounded-lg" />}>
      <DeployStatusCard
        appName={name}
        deployId={deployId}
        state={state}
        onOpenBuild={showRawLog}
      />
    </Suspense>
  ) : null

  return (
    <div className="flex flex-col gap-4">
      <Breadcrumbs
        projectId={app.project_id}
        environmentId={app.environment_id}
        appName={name}
        page="Deploy"
      />

      <DeployStepNav appName={name} attempts={attempts} deployId={deployId} />

      <DeployHeader
        appName={name}
        attempt={attempt}
        outcome={rail.outcome}
        failedStage={rail.failedStage}
        totalMs={rail.totalMs}
        size={imageSizeFromSteps(steps)}
        domain={app.domains?.[0]}
        branch={attempt.source === 'webhook' ? gitSource?.branch : undefined}
        isLive={attempt.rollout_state === 'serving'}
        previousGood={
          lastGood && lastGood.image !== attempt.image ? lastGood : undefined
        }
        lastGood={lastGood}
        build={buildRow}
      />

      {failed ? (
        <section
          aria-label={t('failureCard.title')}
          className="rounded-lg border border-tone-danger-border bg-card p-4 empty:hidden"
        >
          <RunDiagnosis>
            <DeployCauseBanner appName={name} attempt={attempt} />
            <FailureStreak
              appName={name}
              attempts={attempts}
              attempt={attempt}
            />
            <DeployExplainPanel deployId={deployId} failed />
            <DeployAISummaryPanel deployId={deployId} failed />
            <Suspense fallback={<Skeleton className="h-24 w-full" />}>
              <DeployFailureSummaryCard
                appName={name}
                attempt={attempt}
                attempts={attempts}
                stages={failureStages}
                conditions={conditions}
                lines={lines}
                onViewLogs={showRawLog}
              />
            </Suspense>
            <LazyRepairPanel appName={name} deployId={deployId} />
            <DeployExitCard appName={name} deployId={deployId} failed />
          </RunDiagnosis>
        </section>
      ) : null}
      <DeployResumedNotice
        appName={name}
        attempt={attempt}
        canRetry={isLatestAttempt}
      />
      {statusCard}
      <CacheWarningNote appName={name} attempt={attempt} />
      {isLatestAttempt &&
      ['live', 'published', 'deployed'].includes(rail.outcome) ? (
        <Suspense fallback={null}>
          <DeployLiveUrl app={app} />
        </Suspense>
      ) : null}

      <StreamDropBanner
        transport={transport}
        connectionState={connectionState}
        retryAt={retryAt}
        onRetry={retry}
        onSwitchToPolling={switchToPolling}
        downloadUrl={deployLogDownloadURL(name, deployId)}
      />
      {liveState === 'running' ? <NotifyWhenDone /> : null}
      {rail.outcome === 'deploying' ? (
        <DeployPhases
          deployId={deployId}
          running={!attemptFinished}
          lastEventAt={lastEventAt}
          streamHealthy={transport === 'sse' && connectionState === 'open'}
          latestLine={lines.at(-1)?.line ?? null}
          hideSteps={rail.stages.length > 0}
        />
      ) : null}

      <div className="@container">
        <div className="flex flex-col overflow-hidden rounded-lg border border-border bg-card @2xl:flex-row">
          {rail.stages.length > 0 ? (
            <StageRail
              stages={rail.stages}
              selected={selected}
              onSelect={setPicked}
            />
          ) : null}
          <StagePane
            appName={name}
            deployId={deployId}
            attempt={attempt}
            gitSource={gitSource}
            rail={rail}
            selected={selected}
            lines={lines}
            showService={services.size > 1}
            noBuildStep={noBuildStep}
            finished={finished}
            isPaused={isPaused}
            pause={pause}
            resume={resume}
            streamStatus={
              <DeployLiveStatus
                transport={transport}
                connectionState={connectionState}
                lastEventAt={lastEventAt}
                retryAt={retryAt}
                onRetry={retry}
                finished={finished}
                attempt={attempt}
                attempts={attempts}
              />
            }
          />
        </div>
      </div>

      <SecretScanSection appName={name} deploymentId={deployId} />
      <DeployNewErrorTypes appName={name} startedAt={attempt.started_at} />
      {attempt.status === 'succeeded' ? (
        <>
          <DeployImpactCard appName={name} deployId={deployId} />
          <SlowRoutesCard appName={name} deployId={deployId} />
          <ApiChangesCard
            appName={name}
            to={deployId}
            canRead={attempt.rollout_state === 'serving'}
          />
          <PageCheckCard
            appName={name}
            deployId={deployId}
            canRun={attempt.rollout_state === 'serving'}
          />
        </>
      ) : null}
      <DeployMoreSections
        appName={name}
        deployId={deployId}
        attempt={attempt}
        gitSource={gitSource}
        lines={lines}
        noBuildStep={noBuildStep}
        finished={attemptFinished}
        hasBuildStages={(stageData?.stages.length ?? 0) > 0}
        rows={rows}
        state={state}
        nowMs={nowMs}
        conditions={conditions}
        probeAttempts={probeAttempts}
      />

      <DeployQuickLinks appName={name} />
    </div>
  )
}

// The live log stream itself isn't worth faking line by line, so this
// mirrors just the outer chrome: header, meta card, two collapsed
// pipeline sections, a full-width terminal block.
function DeployLogsSkeleton() {
  return (
    <div className="flex h-full flex-col gap-4" aria-hidden="true">
      <Skeleton className="h-4 w-56" />
      <div className="space-y-1.5">
        <Skeleton className="h-7 w-48" />
        <Skeleton className="h-3 w-64 max-w-full" />
      </div>
      <Skeleton className="h-28 w-full rounded-lg" />
      <Skeleton className="h-9 w-72 max-w-full" />
      <Skeleton className="h-64 w-full rounded-lg" />
    </div>
  )
}

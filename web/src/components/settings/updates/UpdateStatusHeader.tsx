import { lazy, Suspense, useEffect, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { toast } from '@/components/ui/toast'
import { formatRelative } from '@/components/kit/formatRelative'
import { useBrand } from '@/hooks/useBrand'
import { useIsRoot } from '@/hooks/useIsRoot'
import { useUpgradeStatus } from '@/hooks/useUpgradeStatus'
import { ATTEMPTS_SECTION_ID, ROLLBACK_SECTION_ID } from '@/lib/updatesAnchors'
import { deriveActions } from '@/lib/upgradeControl'
import { markSeen, useSeen } from '@/lib/upgradeSeen'
import { useUserTimezone } from '@/lib/userPreferences'
import { releaseHistoryQueryOptions } from '@/queries/releases'
import { isHeldByRunningWork } from '@/queries/runningWork'
import {
  selfUpgradeAttemptsQueryOptions,
  selfUpgradePlanQueryOptions,
  selfUpgradeStatusQueryOptions,
  UpgradeRunningError,
  useStartSelfUpgrade,
} from '@/queries/selfUpgrade'
import { useRestartControlPlane } from '@/queries/systemRestart'
import {
  preflightQueryOptions,
  updatesQueryOptions,
  useCheckForUpdates,
  type UpdateStatus,
} from '@/queries/updates'
import { useCancelUpgrade, useRetryUpgrade } from '@/queries/upgradeControl'
import {
  policyQueryOptions,
  scheduleQueryOptions,
  useBackupNow,
  useRecheckPreflight,
} from '@/queries/upgradeSchedule'
import { EdgeUpdateGuidance } from '../EdgeUpdateGuidance'
import { releaseHighlights } from '../releaseHighlights'
import { UpgradeConfirmDialog } from '../UpgradeConfirmDialog'
import { Recovery } from '../UpgradeSafetyCard'
import { HostStepsDialog } from './HostStepsDialog'
import { InstallActions } from './InstallActions'
import { LazySection } from './LazySection'
import { formatWhen, installPlan, relativeTo, viewerWhen } from './installPlan'
import { RestartServerDialog } from './RestartServerDialog'
import { UpdateActionBar, type PrimaryStep } from './UpdateActionBar'
import { ReleaseNotesLink, UpdateChanges } from './UpdateChanges'
import { UpdateMigrations } from './UpdateMigrations'
import { deriveUpgradePhase, isRunPhase } from './updateState'
import { UpdateStatusView } from './UpdateStatusView'
import { UpdateTiles } from './UpdateTiles'
import { UpgradeLiveProgress } from './UpgradeLiveProgress'
import { UpgradeResultCard } from './UpgradeResultCard'
import { upgradeBlockers, type BlockerAction } from './upgradePoints'
import { pastVersions } from './versionHistory'
import { VersionTimeline, type TimelineNext } from './VersionTimeline'
import { isDevelopmentVersion } from '../../../lib/versionLabel'

const RunningWorkNotice = lazy(() => import('../RunningWorkNotice'))

const RECENT_MS = 15 * 60_000
const RELATIVE_TICK_MS = 30_000
const RELOAD_DELAY_MS = 5_000
const MAX_HIGHLIGHTS = 4

const STEP_FOR: Record<BlockerAction, PrimaryStep> = {
  host: 'host',
  fix: 'fix',
  // The running work notice under the hero carries its own choices.
  work: 'none',
  backup: 'backup',
  disk: 'disk',
  recheck: 'recheck',
}

function scrollToSection(id: string) {
  const el = document.getElementById(id)
  if (el instanceof HTMLDetailsElement) el.open = true
  el?.scrollIntoView({ behavior: 'smooth', block: 'start' })
}

// UpdateStatusHeader owns the page's hero: the shared upgrade state, the manual
// re-check, the change preview, and the upgrade controls.
export function UpdateStatusHeader({ initial }: { initial: UpdateStatus }) {
  const { t, i18n } = useTranslation('updates')
  const brand = useBrand()
  const isRoot = useIsRoot()
  const userZone = useUserTimezone()
  const [checking, setChecking] = useState(false)
  const query = useQuery({ ...updatesQueryOptions(), initialData: initial })
  const preflight = useQuery(preflightQueryOptions())
  const schedule = useQuery(scheduleQueryOptions())
  const policy = useQuery(policyQueryOptions())
  const releases = useQuery(releaseHistoryQueryOptions(null))
  const attempts = useQuery(selfUpgradeAttemptsQueryOptions(false))
  const upgradeStatus = useQuery(selfUpgradeStatusQueryOptions())
  const upgrade = useUpgradeStatus()
  const [manualCheckAt, setManualCheckAt] = useState<number | null>(null)
  const [clock, setClock] = useState(() => Date.now())
  useEffect(() => {
    const id = window.setInterval(() => setClock(Date.now()), RELATIVE_TICK_MS)
    return () => window.clearInterval(id)
  }, [])

  const status = query.data
  const edge = status.release_kind === 'edge_image'
  const isRunning = isRunPhase(upgrade.phase)
  const last = upgradeStatus.data?.last_finished ?? null
  const cardDismissed = useSeen('card', last?.id ?? '')
  const lastEnd =
    last && last.outcome !== 'running' && !cardDismissed
      ? last.outcome
      : undefined
  // A success is news only briefly; a failure stays until dismissed or overtaken.
  const lastIsNews =
    last !== null &&
    (lastEnd === 'succeeded'
      ? last.to_version === status.current_version &&
        clock - Date.parse(last.finished_at || last.started_at) < RECENT_MS
      : last.to_version !== status.current_version)
  const finished =
    upgrade.state === 'finished'
      ? upgrade.attempt
      : lastEnd && lastIsNews
        ? (last ?? undefined)
        : undefined
  const end = finished?.outcome === 'running' ? undefined : finished?.outcome
  const phase = isRunning
    ? upgrade.phase
    : deriveUpgradePhase({
        outcome: end,
        checkFailed: query.isRefetchError,
        hostBinaryEdge: edge && preflight.data?.edge?.installable === false,
        scheduleActive:
          schedule.data?.active?.state === 'pending' ||
          schedule.data?.active?.state === 'blocked' ||
          schedule.data?.active?.state === 'running',
        latestVersion: status.latest_version,
        updateAvailable: status.update_available,
      })

  // The new release serves a new dashboard, so load it once this page saw the run.
  const sawRun = useRef(false)
  useEffect(() => {
    if (isRunning) sawRun.current = true
    if (phase !== 'done' || !sawRun.current) return
    const id = window.setTimeout(
      () => window.location.reload(),
      RELOAD_DELAY_MS,
    )
    return () => window.clearTimeout(id)
  }, [phase, isRunning])

  // The plan is only needed to start or retry an update, so idle pages skip it.
  const plan = useQuery({
    ...selfUpgradePlanQueryOptions(''),
    enabled:
      status.update_available ||
      last?.outcome === 'failed' ||
      last?.outcome === 'rolled_back',
  })
  const start = useStartSelfUpgrade()
  const cancel = useCancelUpgrade()
  const retry = useRetryUpgrade()
  const restart = useRestartControlPlane({ inlineError: true })
  const [updateOpen, setUpdateOpen] = useState(false)
  const [restartOpen, setRestartOpen] = useState(false)
  const live = upgradeStatus.data?.progress ?? null
  const failedNow = phase === 'failed' || phase === 'rolledBack'
  const actions = deriveActions({
    running: isRunning,
    stalled: upgrade.stalled,
    failed: false,
    updateAvailable: status.update_available && !edge,
    canApply: plan.data?.can_apply === true && !preflight.data?.blocked,
    step: upgrade.lastStep,
    canCancel: upgrade.canCancel,
    cancelRequested: upgrade.cancelRequested,
  })
  const busy =
    cancel.isPending || retry.isPending || restart.isPending || upgrade.starting
  const startedAtMs = upgrade.startedAt ?? Number.NaN

  const fail = (e: Error) => toast.add({ title: e.message, type: 'error' })
  const attemptId = live?.attempt_id ?? upgrade.attempt?.id ?? ''
  const retryAfterCancel = useRef(false)
  const cancelRun = () => cancel.mutate(attemptId, { onError: fail })
  // The server retries only a failed attempt, so a stuck run is cancelled
  // first and retried once it has failed.
  const retryFailedId = failedNow ? (finished?.id ?? '') : ''
  useEffect(() => {
    if (!retryAfterCancel.current || retryFailedId === '') return
    retryAfterCancel.current = false
    retry.mutate(retryFailedId, { onError: fail })
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [retryFailedId])
  const onRetry = () => {
    if (isRunning) {
      retryAfterCancel.current = true
      cancelRun()
    } else if (retryFailedId !== '' && live?.can_retry !== false) {
      retry.mutate(retryFailedId, { onError: fail })
    } else setUpdateOpen(true)
  }
  const [skipBackup, setSkipBackup] = useState(false)

  const checkForUpdates = useCheckForUpdates()
  const check = () => {
    setChecking(true)
    void checkForUpdates().then((ok) => {
      setChecking(false)
      if (ok) setManualCheckAt(Date.now())
      toast.add(
        ok
          ? { title: t('status.checked'), type: 'info' }
          : { title: t('status.checkFailedTitle'), type: 'error' },
      )
    })
  }

  const serverCheckedAt = status.checked_at ? Date.parse(status.checked_at) : 0
  const checkedAtMs = Math.max(serverCheckedAt, manualCheckAt ?? 0)
  const showChanges = status.update_available && !edge
  const pre = preflight.data
  const planData = plan.data
  const info = upgradeStatus.data?.install
  const install =
    info ??
    (pre?.edge?.runs_in_container
      ? ({ kind: 'container' } as const)
      : undefined)
  const backupAt = upgradeStatus.data?.last_backup_at

  const allBlockers = edge
    ? []
    : upgradeBlockers({ preflight: pre, plan: planData, install: info })
  // With nothing to install, only what stops every future update matters.
  const blockers = showChanges
    ? allBlockers
    : allBlockers.filter((b) => b.action === 'host')
  const top = blockers[0]
  const ahead =
    !status.update_available &&
    (pre?.state === 'ahead_of_releases' ||
      Boolean(
        (pre?.checks ?? []).some(
          (c) => c.code === 'schema_compat' && c.status === 'fail',
        ),
      ))

  const recheckPreflight = useRecheckPreflight()
  const backupNow = useBackupNow()
  const [hostOpen, setHostOpen] = useState(false)
  const recheck = () => {
    recheckPreflight.mutate()
    void upgradeStatus.refetch()
    if (planData) void plan.refetch()
  }

  // A failed attempt with its own fix button below keeps the hero free of a second one.
  const resultOwnsStep =
    failedNow &&
    isRoot &&
    finished?.failure !== undefined &&
    finished.failure.primary !== 'none'
  let primary: PrimaryStep
  if (resultOwnsStep || phase === 'hostBinary') primary = 'none'
  else if (!status.update_available) primary = 'check'
  else if (edge) primary = pre?.edge?.installable ? 'host' : 'check'
  else if (top) primary = STEP_FOR[top.action]
  else if (plan.isPending || preflight.isPending) primary = 'pending'
  else primary = actions.showUpdate ? 'update' : 'check'

  const published = status.published_at ?? pre?.release_published_at
  const highlights = showChanges
    ? releaseHighlights(pre?.release_notes ?? '', MAX_HIGHLIGHTS)
    : []
  const when = showChanges
    ? installPlan({
        policy: policy.data,
        schedule: schedule.data,
        tag: status.latest_version ?? '',
        publishedAt: published,
        now: clock,
      })
    : null
  const serverZone =
    when?.kind === 'at'
      ? (schedule.data?.active?.timezone ?? '')
      : (policy.data?.timezone ?? '')
  const zone =
    serverZone ||
    schedule.data?.server_timezone ||
    policy.data?.server_timezone ||
    'UTC'
  const viewerZone =
    userZone || Intl.DateTimeFormat().resolvedOptions().timeZone
  const timeOf = (at: Date) => ({
    detail: formatWhen(at, zone, clock, i18n.language),
    viewerTime: viewerWhen(at, zone, viewerZone, i18n.language),
  })

  let summary: string
  if (isRunning || finished) summary = ''
  else if (top?.action === 'host') summary = t('hero.hostOnly')
  else if (top)
    summary = t('hero.fixFirst', { what: t(`points.blocked.${top.reason}`) })
  else if (phase === 'hostBinary') summary = ''
  else if (edge && status.update_available) summary = t('edge.intro')
  else if (when && 'at' in when) {
    const values = {
      date: timeOf(when.at).detail,
      relative: relativeTo(when.at, clock, i18n.language),
    }
    summary =
      when.kind === 'ageWait'
        ? t(
            when.windowed
              ? 'overview.install.ageWait'
              : 'overview.install.ageWaitNoWindow',
            { ...values, days: when.days },
          )
        : t(`overview.install.${when.kind}`, values)
  } else if (when?.kind === 'held')
    summary = t('overview.install.held', { reason: when.reason })
  else if (when) summary = t(`overview.install.${when.kind}`)
  else if (status.update_available) summary = t('hero.manualLine')
  else if (ahead)
    summary = t('hero.aheadLine', { latest: pre?.latest_version ?? '' })
  else if (phase === 'upToDate') summary = t('hero.upToDateLine')
  else summary = ''

  const idleWindow =
    policy.data &&
    policy.data.mode !== 'off' &&
    !policy.data.paused &&
    policy.data.effective !== 'paused'
      ? policy.data.next_window
      : null
  let next: TimelineNext | undefined
  if (isRunning) {
    next = {
      version: upgrade.target || (status.latest_version ?? ''),
      label: t('timeline.installing'),
      tone: 'ready',
    }
  } else if (status.update_available && status.latest_version) {
    // A blocked update has no honest install time.
    const at = !top && when && 'at' in when ? timeOf(when.at) : null
    next = {
      version: status.latest_version,
      label: top
        ? t('timeline.blocked')
        : at
          ? t('timeline.installs')
          : t('timeline.available'),
      tone: top ? 'blocked' : 'ready',
      ...(at ?? (edge || top ? {} : { detail: t('timeline.unscheduled') })),
    }
  } else if (idleWindow) {
    next = {
      label: t('timeline.window'),
      tone: 'idle',
      ...timeOf(new Date(idleWindow.start)),
    }
  }

  const barHandlers = {
    checking,
    onCheck: check,
    onUpdate: () => setUpdateOpen(true),
    onBackup: () => backupNow.mutate(undefined, { onError: fail }),
    onRecheck: recheck,
    onHostSteps: () => setHostOpen(true),
    onCancel: cancelRun,
    onRetry,
    onRestart: () => setRestartOpen(true),
    onViewLogs: () => scrollToSection(ATTEMPTS_SECTION_ID),
  }
  const actionBar =
    upgrade.stalled || phase === 'done' ? null : isRunning ? (
      <UpdateActionBar
        {...barHandlers}
        primary="none"
        running={actions}
        busy={busy}
      />
    ) : (
      <InstallActions
        {...barHandlers}
        primary={primary}
        busy={busy || recheckPreflight.isPending || backupNow.isPending}
        canSchedule={showChanges && planData?.can_apply === true}
        onHostSteps={() => setHostOpen(true)}
        onRollback={
          pre?.rollback_version
            ? () => scrollToSection(ROLLBACK_SECTION_ID)
            : undefined
        }
      />
    )
  return (
    <UpdateStatusView
      phase={phase}
      brandName={brand.Name}
      latestVersion={status.latest_version}
      targetVersion={
        isRunning ? upgrade.target : (finished?.to_version ?? undefined)
      }
      edge={edge}
      ahead={ahead}
      devBuild={isDevelopmentVersion(status.current_version)}
      lastChecked={
        checkedAtMs > 0 ? formatRelative(new Date(checkedAtMs)) : null
      }
      lastBackup={backupAt ? formatRelative(new Date(backupAt)) : null}
      install={install}
      errorMessage={query.error?.message}
      summary={summary}
      actions={actionBar}
      chip={
        blockers.length > 0 && !isRunning ? (
          <button
            type="button"
            aria-haspopup="dialog"
            onClick={() => setHostOpen(true)}
            className="inline-flex h-5 items-center gap-1 rounded-full border border-tone-warning-border bg-tone-warning-soft px-2 text-xs font-medium text-tone-warning outline-none hover:underline focus-visible:ring-2 focus-visible:ring-ring pointer-coarse:min-h-8"
          >
            <TriangleAlertGlassIcon aria-hidden="true" className="size-3" />
            {t('fix.count', { count: blockers.length })}
          </button>
        ) : null
      }
      notesLink={
        !isRunning &&
        showChanges &&
        highlights.length === 0 &&
        status.release_url ? (
          <ReleaseNotesLink
            url={status.release_url}
            label={t('quick.rows.notes')}
          />
        ) : null
      }
      visual={
        <VersionTimeline
          next={next}
          current={status.current_version}
          past={pastVersions(
            releases.data,
            attempts.data,
            status.current_version,
          )}
        />
      }
    >
      {!isRunning &&
      planData?.can_apply === true &&
      isHeldByRunningWork(pre) ? (
        <Suspense fallback={null}>
          <RunningWorkNotice
            plan={planData}
            scheduled={Boolean(schedule.data?.active)}
            skipBackup={skipBackup}
          />
        </Suspense>
      ) : null}
      {upgrade.starting && !isRunning ? (
        <p role="status" className="text-sm text-muted-foreground">
          {t('control.starting')}
        </p>
      ) : null}
      {isRunning ? (
        <UpgradeLiveProgress
          stage={upgrade.stage}
          step={upgrade.lastStep}
          percent={upgrade.view.percent}
          startedAtMs={Number.isNaN(startedAtMs) ? upgrade.now : startedAtMs}
          lastProgressMs={upgrade.lastProgressAt}
          now={upgrade.now}
          downloadedBytes={upgrade.downloadedBytes}
          totalBytes={upgrade.totalBytes}
          stalled={upgrade.stalled}
          slow={upgrade.slow}
          reconnecting={upgrade.state === 'reconnecting'}
          actions={actions}
          busy={busy}
          message={live?.message}
          onCancel={cancelRun}
          onRetry={onRetry}
          onRestart={() => setRestartOpen(true)}
          onRetryNow={upgrade.refetch}
        />
      ) : null}
      {!isRunning && finished ? (
        <UpgradeResultCard
          attempt={finished}
          verified={upgradeStatus.data?.verified === true}
          releaseUrl={
            status.latest_version === finished.to_version && !showChanges
              ? status.release_url
              : null
          }
          onDismiss={() => markSeen('card', finished.id)}
        />
      ) : null}
      {!isRunning && phase === 'hostBinary' && pre?.edge ? (
        <EdgeUpdateGuidance
          edge={pre.edge}
          updateAvailable={pre.update_available}
        />
      ) : null}
      {!isRunning && (showChanges || phase === 'upToDate') ? (
        <UpdateTiles
          plan={showChanges ? planData : undefined}
          migrations={
            planData?.pending_migrations ??
            pre?.migrations_to_apply ??
            undefined
          }
          skipBackup={skipBackup}
          blockers={blockers}
        />
      ) : null}
      {!isRunning && highlights.length > 0 ? (
        <UpdateChanges
          highlights={highlights}
          published={published}
          url={status.release_url}
        />
      ) : null}
      <RestartServerDialog
        open={restartOpen}
        onOpenChange={setRestartOpen}
        pending={restart.isPending}
        error={restart.isError ? restart.error.message : undefined}
        onConfirm={() =>
          restart.mutate(undefined, { onSuccess: () => setRestartOpen(false) })
        }
      />
      <HostStepsDialog
        open={hostOpen}
        onOpenChange={setHostOpen}
        install={info}
        blockers={blockers}
        plan={edge ? undefined : planData}
        backingUp={backupNow.isPending}
        onBackup={barHandlers.onBackup}
        rechecking={recheckPreflight.isPending}
        onRecheck={recheck}
      >
        {edge && pre?.edge ? (
          <EdgeUpdateGuidance
            edge={pre.edge}
            updateAvailable={pre.update_available}
          />
        ) : null}
      </HostStepsDialog>
      {planData ? (
        <UpgradeConfirmDialog
          open={updateOpen}
          onOpenChange={setUpdateOpen}
          plan={planData}
          skipBackup={skipBackup}
          pending={start.isPending}
          error={start.isError ? start.error.message : undefined}
          onConfirm={(ack) =>
            start.mutate(
              {
                target: planData.target_version,
                ack,
                ...(skipBackup ? { skip_backup: true } : {}),
              },
              {
                onSuccess: () => setUpdateOpen(false),
                onError: (err) => {
                  if (err instanceof UpgradeRunningError) setUpdateOpen(false)
                },
              },
            )
          }
        >
          {info?.pinned_image ? (
            <p className="break-words text-tone-warning">
              {t('hero.pinned', { image: info.pinned_image })}
            </p>
          ) : null}
          {planData.signature_pinned !== undefined ? (
            <p className="text-muted-foreground">
              {planData.signature_pinned
                ? t('selfUpgrade.pinned', {
                    version: planData.signature_pinned_version ?? '',
                  })
                : t('selfUpgrade.notPinned')}
            </p>
          ) : null}
          {(planData.pending_migrations ?? 0) > 0 ? (
            <div className="rounded-lg border border-border">
              <LazySection title={t('changes.migrations.title')}>
                <UpdateMigrations />
              </LazySection>
            </div>
          ) : null}
          <Recovery
            plan={planData}
            skipBackup={skipBackup}
            onSkipBackupChange={setSkipBackup}
          />
        </UpgradeConfirmDialog>
      ) : null}
    </UpdateStatusView>
  )
}

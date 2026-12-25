import { lazy, Suspense, useEffect, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { toast } from '@/components/ui/toast'
import {
  preflightQueryOptions,
  updatesQueryOptions,
  type UpdateStatus,
} from '@/queries/updates'
import { selfUpgradeStatusQueryOptions } from '@/queries/selfUpgrade'
import { useUpgradeStatus } from '@/hooks/useUpgradeStatus'
import { Button } from '@/components/ui/button'
import { CliFallback } from '../CliFallback'
import { CopyCommand } from '../CopyCommand'
import { ATTEMPTS_SECTION_ID } from '@/lib/updatesAnchors'
import { deriveActions } from '@/lib/upgradeControl'
import { useCancelUpgrade, useRetryUpgrade } from '@/queries/upgradeControl'
import { useRestartControlPlane } from '@/queries/systemRestart'
import {
  selfUpgradePlanQueryOptions,
  UpgradeRunningError,
  useStartSelfUpgrade,
} from '@/queries/selfUpgrade'
import { UpgradeConfirmDialog } from '../UpgradeConfirmDialog'
import { RestartServerDialog } from './RestartServerDialog'
import { UpdateActionBar } from './UpdateActionBar'
import { UpgradeLiveProgress } from './UpgradeLiveProgress'
import { markSeen, useSeen } from '@/lib/upgradeSeen'
import { UpgradeResultCard } from './UpgradeResultCard'
import { scheduleQueryOptions } from '@/queries/upgradeSchedule'
import { formatRelative } from '@/components/kit/formatRelative'
import { UpdateChanges } from './UpdateChanges'
import { deriveUpgradePhase, isRunPhase } from './updateState'
import { UpdateStatusView } from './UpdateStatusView'
import { isHeldByRunningWork } from '@/queries/runningWork'

const RunningWorkNotice = lazy(() => import('../RunningWorkNotice'))

const RECENT_MS = 15 * 60_000
const RELATIVE_TICK_MS = 30_000
const RELOAD_DELAY_MS = 5_000

// Server blocker codes with their own copy; others show the server's reason.
const BLOCKERS = [
  'no_socket',
  'socket_denied',
  'podman',
  'no_container_id',
  'unknown_container',
  'swarm',
  'kubernetes',
  'auto_remove',
  'shared_network',
  'data_not_on_volume',
  'nested_mount',
  'not_root',
  'no_systemd',
  'no_systemd_run',
] as const

// UpdateStatusHeader owns the page's hero: the shared upgrade state, the manual
// re-check, the change preview, and the upgrade controls.
export function UpdateStatusHeader({ initial }: { initial: UpdateStatus }) {
  const { t } = useTranslation('updates')
  const [checking, setChecking] = useState(false)
  const query = useQuery({ ...updatesQueryOptions(), initialData: initial })
  const preflight = useQuery(preflightQueryOptions())
  const schedule = useQuery(scheduleQueryOptions())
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
        checking,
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
  const busy = cancel.isPending || retry.isPending || restart.isPending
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

  const check = () => {
    setChecking(true)
    setManualCheckAt(Date.now())
    void query.refetch().then((r) => {
      setChecking(false)
      toast.add(
        r.isError
          ? { title: t('status.checkFailedTitle'), type: 'error' }
          : { title: t('status.checked'), type: 'info' },
      )
    })
  }

  const serverCheckedAt = status.checked_at ? Date.parse(status.checked_at) : 0
  const checkedAtMs = Math.max(serverCheckedAt, manualCheckAt ?? 0)
  const showChanges = status.update_available && !edge
  const info = upgradeStatus.data?.install
  const install =
    info ??
    (preflight.data?.edge?.runs_in_container
      ? ({ kind: 'container' } as const)
      : undefined)
  const blockedReason = info?.blocker
    ? t(
        `hero.why.${BLOCKERS.find((b) => b === info.blocker) ?? 'unsupported'}`,
        { reason: info.reason ?? '' },
      )
    : phase === 'available' && plan.data?.can_apply === false
      ? t('selfUpgrade.hostOnly', {
          reason: plan.data.cannot_apply_reason ?? '',
        })
      : ''
  const fixCommand =
    info?.fix_command || info?.manual_command || plan.data?.command
  const recheck = () => {
    check()
    void upgradeStatus.refetch()
    if (plan.data) void plan.refetch()
  }
  const backupAt = upgradeStatus.data?.last_backup_at
  return (
    <UpdateStatusView
      phase={phase}
      currentVersion={status.current_version}
      latestVersion={status.latest_version}
      targetVersion={
        isRunning ? upgrade.target : (finished?.to_version ?? undefined)
      }
      edge={edge}
      lastChecked={
        checkedAtMs > 0 ? formatRelative(new Date(checkedAtMs)) : null
      }
      lastBackup={backupAt ? formatRelative(new Date(backupAt)) : null}
      install={install}
      checking={checking}
      errorMessage={query.error?.message}
      releaseUrl={status.release_url}
      onCheck={check}
      hideActions
      actions={
        upgrade.stalled || phase === 'done' ? null : (
          <UpdateActionBar
            actions={actions}
            targetVersion={
              plan.data?.target_version ?? status.latest_version ?? ''
            }
            checking={checking}
            canRestart={!isRunning}
            busy={busy}
            releaseUrl={status.release_url}
            onCheck={check}
            onUpdate={() => setUpdateOpen(true)}
            onCancel={cancelRun}
            onRetry={onRetry}
            onRestart={() => setRestartOpen(true)}
            onViewLogs={() => {
              const el = document.getElementById(ATTEMPTS_SECTION_ID)
              if (el instanceof HTMLDetailsElement) el.open = true
              el?.scrollIntoView({ behavior: 'smooth', block: 'start' })
            }}
          />
        )
      }
    >
      {blockedReason && !isRunning ? (
        <div className="space-y-2 rounded-lg border border-tone-warning-border bg-tone-warning-soft px-3 py-2 text-sm">
          <p>{blockedReason}</p>
          <div className="flex flex-wrap items-start gap-2">
            <Button type="button" size="sm" variant="outline" onClick={recheck}>
              {t('status.checkNow')}
            </Button>
            {fixCommand ? (
              <CliFallback>
                <CopyCommand
                  label={t('selfUpgrade.hostCommand')}
                  command={fixCommand}
                />
              </CliFallback>
            ) : null}
          </div>
        </div>
      ) : null}
      {!isRunning &&
      plan.data?.can_apply === true &&
      isHeldByRunningWork(preflight.data) ? (
        <Suspense fallback={null}>
          <RunningWorkNotice
            plan={plan.data}
            scheduled={Boolean(schedule.data?.active)}
            skipBackup={skipBackup}
          />
        </Suspense>
      ) : null}
      {info?.pinned_image ? (
        <p className="text-sm break-all text-tone-warning">
          {t('hero.pinned', { image: info.pinned_image })}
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
          onCancel={cancelRun}
          onRetry={onRetry}
          onRestart={() => setRestartOpen(true)}
          onRetryNow={upgrade.refetch}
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
      {plan.data ? (
        <UpgradeConfirmDialog
          open={updateOpen}
          onOpenChange={setUpdateOpen}
          plan={plan.data}
          pending={start.isPending}
          error={start.isError ? start.error.message : undefined}
          onConfirm={(ack) =>
            start.mutate(
              {
                target: plan.data.target_version,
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
        />
      ) : null}
      {!isRunning && finished ? (
        <UpgradeResultCard
          attempt={finished}
          verified={upgradeStatus.data?.verified === true}
          releaseUrl={
            status.latest_version === finished.to_version
              ? status.release_url
              : null
          }
          onDismiss={() => markSeen('card', finished.id)}
        />
      ) : null}
      {isRunning ? null : (
        <UpdateChanges
          status={status}
          showChanges={showChanges}
          skipBackup={skipBackup}
          onSkipBackupChange={setSkipBackup}
          onRequestUpgrade={() => setUpdateOpen(true)}
        />
      )}
    </UpdateStatusView>
  )
}

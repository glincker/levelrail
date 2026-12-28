import { useEffect } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import {
  selfUpgradeAttemptsQueryOptions,
  selfUpgradePlanQueryOptions,
  selfUpgradeStatusQueryOptions,
  STARTING_UPGRADE_KEY,
  UPGRADE_POLL_MS,
  useStartingUpgrade,
  type SelfUpgradeAttempt,
} from '../queries/selfUpgrade'
import { buildPipeline, type PipelineView } from '../lib/upgradePhases'
import {
  clearUpgrade,
  rememberUpgrade,
  useUpgradeTrack,
} from '../lib/upgradeTracker'
import { isStalled, UPGRADE_STALL_MS } from '../lib/upgradeControl'
import { useNow } from '../lib/upgradeTime'
import {
  canCancelRun,
  deriveUpgradePhase,
  expectedQuietMs,
  runningStage,
  type UpgradePhase,
  type UpgradeStage,
} from '../components/settings/updates/updateState'
import { useIsRoot } from './useIsRoot'

export type UpgradePhaseState = 'idle' | 'running' | 'reconnecting' | 'finished'

export interface UpgradeStatus {
  state: UpgradePhaseState
  /** 'idle' when no attempt is running or just finished. */
  phase: UpgradePhase
  stage: UpgradeStage
  target: string
  attempt: SelfUpgradeAttempt | undefined
  view: PipelineView
  startedAt: number | null
  lastStep: string
  /** A restart or silence that has outlasted what the server expects. */
  slow: boolean
  stalled: boolean
  canCancel: boolean
  cancelRequested: boolean
  /** A start or retry was accepted and no attempt has appeared yet. */
  starting: boolean
  lastProgressAt: number
  now: number
  downloadedBytes?: number
  totalBytes?: number
  refetch: () => void
}

const IDLE_POLL_MS = UPGRADE_POLL_MS * 10

// One derivation for the global bar, the sidebar item and the page. Cached
// data survives request failures, so a restart is a phase, not an error.
export function useUpgradeStatus(): UpgradeStatus {
  const isRoot = useIsRoot()
  const track = useUpgradeTrack()
  const starting = useStartingUpgrade()
  const client = useQueryClient()
  const plan = useQuery({
    ...selfUpgradePlanQueryOptions(''),
    enabled: isRoot && track !== null,
  })
  const attempts = useQuery({
    ...selfUpgradeAttemptsQueryOptions(false),
    enabled: isRoot,
    refetchInterval: (q) =>
      (q.state.data ?? []).some((a) => a.outcome === 'running') ||
      track ||
      starting
        ? UPGRADE_POLL_MS
        : IDLE_POLL_MS,
  })
  const serverStatus = useQuery({
    ...selfUpgradeStatusQueryOptions(),
    enabled: isRoot,
    refetchInterval: track || starting ? UPGRADE_POLL_MS : IDLE_POLL_MS,
  })
  const list = attempts.data ?? []
  const fromStatus = serverStatus.data?.running
  const running =
    list.find((a) => a.outcome === 'running') ??
    (fromStatus && !list.some((a) => a.id === fromStatus.id)
      ? fromStatus
      : undefined)
  const tracked = track ? list.find((a) => a.id === track.id) : undefined
  const finished =
    tracked && tracked.outcome !== 'running' ? tracked : undefined
  const attempt = running ?? finished
  const failing = attempts.isError || attempts.failureCount > 0

  let state: UpgradePhaseState = 'idle'
  if (running) state = failing ? 'reconnecting' : 'running'
  else if (finished) state = 'finished'
  else if (track && (failing || attempts.isPending)) state = 'reconnecting'
  if (!isRoot) state = 'idle'
  const live = state === 'running' || state === 'reconnecting'
  const now = useNow(live)

  const view = buildPipeline(plan.data?.steps ?? [], attempt)
  const step = view.currentStep || track?.step || ''
  const unreachable = state === 'reconnecting'
  const stage = runningStage(step, unreachable)
  const progress = serverStatus.data?.progress ?? undefined
  const signature = [
    progress?.bytes_downloaded ?? '',
    step,
    attempt?.steps.length ?? 0,
    attempt?.log.length ?? 0,
  ].join('|')
  const expectedMs = progress
    ? expectedQuietMs(
        progress.stall_seconds,
        plan.data?.downtime_seconds,
        UPGRADE_STALL_MS,
      )
    : (track?.expectedMs ?? UPGRADE_STALL_MS)
  const quiet = live && (unreachable || stage === 'restart')
  const slow =
    quiet &&
    track?.quietSince !== undefined &&
    now - track.quietSince > expectedMs
  const changedAt = track?.changedAt ?? now
  const stalled =
    live &&
    !quiet &&
    isStalled({
      serverStalled: progress?.stalled,
      lastProgressAt: progress?.last_progress_at,
      lastChangeAt: changedAt,
      now,
    })

  useEffect(() => {
    if (running) {
      const same = track?.id === running.id
      rememberUpgrade({
        id: running.id,
        target: running.to_version,
        step: running.current_step,
        startedAt: Date.parse(running.started_at),
        signature,
        changedAt:
          same && track.signature === signature ? track.changedAt : Date.now(),
        quietSince: quiet ? (track?.quietSince ?? Date.now()) : undefined,
        expectedMs,
      })
    } else if (track && unreachable) {
      if (track.quietSince === undefined)
        rememberUpgrade({ ...track, quietSince: Date.now() })
    } else if (track && !attempts.isPending && !failing && !tracked) {
      clearUpgrade()
    }
  }, [
    running,
    track,
    tracked,
    attempts.isPending,
    failing,
    signature,
    quiet,
    unreachable,
    expectedMs,
  ])

  const appeared =
    running !== undefined ||
    (starting?.known != null &&
      list.some((a) => !starting.known?.includes(a.id)))

  useEffect(() => {
    if (!starting) return
    const clear = () => client.setQueryData(STARTING_UPGRADE_KEY, null)
    const left = appeared ? 0 : starting.since + UPGRADE_STALL_MS - Date.now()
    const id = window.setTimeout(clear, Math.max(left, 0))
    return () => window.clearTimeout(id)
  }, [starting, appeared, client])

  const outcome = finished?.outcome
  const phase =
    state === 'idle'
      ? 'idle'
      : deriveUpgradePhase({
          running: live,
          step,
          unreachable,
          outcome: outcome === 'running' ? undefined : outcome,
        })
  const lastProgressRaw = Date.parse(progress?.last_progress_at ?? '')
  return {
    state,
    phase,
    stage,
    target: attempt?.to_version ?? track?.target ?? '',
    attempt,
    view,
    lastStep: step,
    startedAt: attempt
      ? Date.parse(attempt.started_at)
      : (track?.startedAt ?? null),
    slow,
    stalled,
    canCancel:
      live &&
      canCancelRun({
        step,
        unreachable,
        serverCanCancel: progress?.can_cancel,
      }),
    cancelRequested: live && progress?.cancel_requested === true,
    starting: isRoot && starting !== null && !appeared,
    lastProgressAt: Math.max(
      Number.isNaN(lastProgressRaw) ? 0 : lastProgressRaw,
      changedAt,
    ),
    now,
    downloadedBytes: progress?.bytes_downloaded,
    totalBytes: progress?.total_bytes ?? undefined,
    refetch: () => {
      void attempts.refetch()
      void serverStatus.refetch()
    },
  }
}

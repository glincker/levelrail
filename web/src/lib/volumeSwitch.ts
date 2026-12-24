import { fetchAppContainers } from '../queries/appContainers'
import { fetchApp, restartApp } from '../queries/apps'
import { fetchAppStatus } from '../queries/appStatus'
import { applyPending, fetchPendingChanges } from '../queries/appTimeline'
import {
  fetchVolumeBackupSchedule,
  setVolumeBackupSchedule,
  type VolumeBackupScheduleRecord,
} from '../queries/volumeBackupSchedule'
import type { AppDetail, AppVolume } from '../types/appDetail'
import type { ComposeStack } from '../types/compose'
import type { DeployAttempt } from '../types/deployAttempt'
import type { OrphanedVolume } from '../queries/orphanedVolumes'
import { ApiError } from './apiError'
import { apiRequest } from './apiRequest'

const POLL_MS = Number(import.meta.env.VITE_VOLUME_SWITCH_POLL_MS) || 3_000
const ROLLOUT_LIMIT_MS =
  Number(import.meta.env.VITE_VOLUME_SWITCH_TIMEOUT_MS) || 600_000

const LOGICAL_NAME = /^[a-z][a-z0-9-]*$/
const RESTORED_SUFFIX = /-r[0-9a-f]{6}$/
// What a container name has after its release's name, for every replica but the first.
const REPLICA_SUFFIX = /-r[1-9]\d*$/
const RUNS_TO_COMPLETION = /^(no|on-failure(:.*)?)$/

export type SwitchRefusal =
  | 'name'
  | 'notAttached'
  | 'alreadyUsed'
  | 'stack'
  | 'managed'
  | 'missing'
  | 'changed'
  | 'spread'
  | 'stopped'
  | 'oneShot'
  | 'pending'
  | 'unreadable'
  | 'notStarted'
  | 'timeout'
  | 'undone'
  | 'restartNeeded'
  | 'halfway'

interface SwitchErrorDetails {
  from?: string
  to?: string
  /** Docker volume this is about, when not the restored one. */
  name?: string
  /** What the server said, or the failure that was undone. */
  cause?: unknown
  /** Volume whose backup schedule this left paused. */
  paused?: string
}

export class VolumeSwitchError extends Error {
  readonly reason: SwitchRefusal
  readonly details: SwitchErrorDetails
  constructor(reason: SwitchRefusal, details: SwitchErrorDetails = {}) {
    super(reason)
    this.name = 'VolumeSwitchError'
    this.reason = reason
    this.details = details
  }
}

/** What the user confirms. The app must still match it when the switch runs. */
export interface VolumeSwitchPlan {
  app: string
  nodeId: string
  from: string
  to: string
  path: string
  before: AppVolume[]
  hasSchedule: boolean
  /** The schedule is paused, so its copy will be too. */
  schedulePaused: boolean
  back?: boolean
  /** Set with back: the old volume's schedule was running before the switch. */
  resumeSchedule?: boolean
}

export interface VolumeSwitchResult {
  /** False when the volume the app uses now has no running copy of the schedule. */
  scheduleMoved: boolean
  /** The schedule was paused before the switch, so its copy is too. */
  schedulePaused: boolean
  /** This paused a running schedule, so going back must start it again. */
  resumeSchedule: boolean
  /** False when the server could not show what the containers mount. */
  verified: boolean
}

type Schedule = VolumeBackupScheduleRecord & { paused?: boolean }

const appPath = (app: string) => `/api/v1/apps/${encodeURIComponent(app)}`

export const appVolumePrefix = (app: string) => `app-${app}-`

/** The name the app lists a Docker volume under, or null when it can never mount it. */
export function mountableLogicalName(
  app: string,
  dockerName: string,
): string | null {
  const prefix = appVolumePrefix(app)
  if (!dockerName.startsWith(prefix)) return null
  const name = dockerName.slice(prefix.length)
  return LOGICAL_NAME.test(name) ? name : null
}

/** A new Docker volume name the app can mount, unlike the server's "clone-" default. */
export function mountableVolumeName(app: string, volume: string): string {
  const bytes = crypto.getRandomValues(new Uint8Array(3))
  const suffix = Array.from(bytes, (b) => b.toString(16).padStart(2, '0'))
  return `${appVolumePrefix(app)}${volume.replace(RESTORED_SUFFIX, '')}-r${suffix.join('')}`
}

// A compose service is named "<stack>-<key>", so only the app's own name prefixes can be its stack.
async function inComposeStack(app: string): Promise<boolean> {
  const parts = app.split('-')
  for (let n = parts.length; n > 0; n--) {
    const candidate = parts.slice(0, n).join('-')
    if (!candidate) continue
    try {
      const stack = await apiRequest<ComposeStack>(
        `${appPath(candidate)}/compose`,
        { fallbackMessage: 'load compose stack failed' },
      )
      // The server answers for a plain app too: itself as the only service, with no revision.
      if (!stack.revision && candidate === app) continue
      if (stack.services.some((s) => s.name === app)) return true
    } catch (err) {
      if (err instanceof ApiError && err.status === 403) {
        throw new VolumeSwitchError('unreadable')
      }
      const notAStack =
        err instanceof ApiError && [404, 501].includes(err.status)
      if (!notAStack) throw err
    }
  }
  return false
}

// The swap moves one volume on one server and needs a restart to take effect.
function refuseUnsafe(app: AppDetail) {
  if (app.managed_by_stack) throw new VolumeSwitchError('managed')
  const elsewhere = (node: string) =>
    node !== (app.node_id ?? '') && !(node === '' && app.node_is_local)
  if (app.workload === 'per-node' || app.replica_nodes?.some(elsewhere)) {
    throw new VolumeSwitchError('spread')
  }
  // Restarting it would run its job again.
  if (RUNS_TO_COMPLETION.test(app.health?.restart ?? '')) {
    throw new VolumeSwitchError('oneShot')
  }
  if (app.suspended) throw new VolumeSwitchError('stopped')
}

// Mounting a name that is not on the app's server would start the app on a new, empty volume.
async function onAppServer(
  app: AppDetail,
  dockerName: string,
): Promise<boolean> {
  // A volume that a kept previous release still mounts does not count as unused.
  const containers = await fetchAppContainers(app.name).catch(() => [])
  if (
    containers.some(
      (c) =>
        !c.unavailable.includes('health') &&
        c.mounts.some((m) => m.source === dockerName),
    )
  ) {
    return true
  }
  const unused =
    (await apiRequest<OrphanedVolume[] | null>(
      '/api/v1/system/volumes/orphaned',
      { fallbackMessage: 'check restored volume failed' },
    )) ?? []
  return unused.some(
    (v) =>
      v.name === dockerName &&
      !v.unreachable &&
      (v.node_id
        ? v.node_id === app.node_id
        : !app.node_id || app.node_is_local === true),
  )
}

// A restart that applies other changes would also mount the new volume, even when the switch is refused.
async function refusePending(app: string) {
  if ((await fetchPendingChanges(app))?.pending) {
    throw new VolumeSwitchError('pending')
  }
}

export async function planVolumeSwitch(
  appName: string,
  from: string,
  dockerName: string,
): Promise<VolumeSwitchPlan> {
  const to = mountableLogicalName(appName, dockerName)
  if (!to) throw new VolumeSwitchError('name')
  const app = await fetchApp(appName)
  const before = app.volumes ?? []
  if (before.some((v) => v.name === to)) {
    throw new VolumeSwitchError('alreadyUsed')
  }
  const current = before.find((v) => v.name === from)
  if (!current) throw new VolumeSwitchError('notAttached')
  refuseUnsafe(app)
  if (await inComposeStack(appName)) throw new VolumeSwitchError('stack')
  if (!(await onAppServer(app, dockerName))) {
    throw new VolumeSwitchError('missing')
  }
  await refusePending(appName)
  const schedule: Schedule = await fetchVolumeBackupSchedule(appName, from)
  return {
    app: appName,
    nodeId: app.node_id ?? '',
    from,
    to,
    path: current.container_path,
    before,
    hasSchedule: !!schedule.schedule,
    schedulePaused: !!schedule.schedule && schedule.paused === true,
  }
}

/** The plan that puts the old volume back after plan has run with this result. */
export function reversePlan(
  plan: VolumeSwitchPlan,
  { resumeSchedule }: VolumeSwitchResult,
): VolumeSwitchPlan {
  return {
    ...plan,
    from: plan.to,
    to: plan.from,
    before: volumesAfter(plan),
    back: true,
    resumeSchedule,
  }
}

function volumesAfter(plan: VolumeSwitchPlan): AppVolume[] {
  return plan.before.map((v) =>
    v.name === plan.from ? { ...v, name: plan.to } : v,
  )
}

function sameVolumes(a: AppVolume[], b: AppVolume[]): boolean {
  return (
    a.length === b.length &&
    a.every(
      (v, i) =>
        v.name === b[i]?.name && v.container_path === b[i]?.container_path,
    )
  )
}

function putVolumes(app: string, volumes: AppVolume[]) {
  return apiRequest<unknown>(`${appPath(app)}/volumes`, {
    method: 'PUT',
    body: { volumes },
    fallbackMessage: 'set app volumes failed',
  })
}

function setPaused(app: string, volume: string, paused: boolean) {
  return apiRequest<unknown>(
    `${appPath(app)}/volumes/${encodeURIComponent(volume)}/backup-schedule/${paused ? 'pause' : 'resume'}`,
    { method: 'POST', fallbackMessage: 'change backup schedule failed' },
  )
}

async function moveSchedule(plan: VolumeSwitchPlan, from: Schedule) {
  // The old volume kept its own schedule, so going back only starts it again.
  if (plan.back) {
    if (plan.resumeSchedule) await setPaused(plan.app, plan.to, false)
    return
  }
  if (!from.schedule || !from.target_id) return
  await setVolumeBackupSchedule(plan.app, plan.to, {
    target_id: from.target_id,
    schedule: from.schedule,
    retain: from.retain,
    retain_days: from.retain_days,
    sqlite_path: from.sqlite_path,
    continuous: from.continuous ? true : undefined,
  })
  await setPaused(plan.app, plan.to, from.paused === true)
}

/** An answer that rules out the request took effect; any other failure is ambiguous. */
function refusedByServer(err: unknown): boolean {
  return (
    err instanceof ApiError &&
    err.status >= 400 &&
    err.status < 500 &&
    err.status !== 408
  )
}

function fetchDeploy(app: string, id: string): Promise<DeployAttempt> {
  return apiRequest<DeployAttempt>(
    `${appPath(app)}/deploys/${encodeURIComponent(id)}`,
    { fallbackMessage: 'load deploy failed' },
  )
}

async function latestDeployId(app: string): Promise<string> {
  try {
    return (await fetchDeploy(app, 'latest')).id
  } catch (err) {
    if (err instanceof ApiError && err.status === 404) return ''
    throw err
  }
}

/** waiting: not only on the new volume yet; unreadable: look again; hidden: never shown. */
type MountsSeen = 'waiting' | 'moved' | 'unreadable' | 'hidden'

/** What the server reported before the restart. */
interface RolloutStart {
  deployId: string
  heldUntil?: string
}

// A server without the route is trusted; any other failure is worth another look.
function unsupported(err: unknown): boolean {
  return refusedByServer(err) || (err instanceof ApiError && err.status === 501)
}

// The release this restart replaced may be kept as a rollback target. It gets no traffic.
// A Next.js grace window can leave the time unchanged; then only the new and the held release may run.
async function previousHeld(
  app: string,
  before: string | undefined,
  releases: number,
): Promise<boolean> {
  const until = await fetchApp(app).then(
    (a) => a.previous_release_held_until,
    () => undefined,
  )
  return (
    !!until &&
    (until !== before || releases === 2) &&
    Date.parse(until) > Date.now()
  )
}

// A restart keeps the image, so an older pass can report it as serving: check
// the live mounts too.
async function lookAtMounts(
  plan: VolumeSwitchPlan,
  heldBefore?: string,
): Promise<MountsSeen> {
  let ready = false
  let onOld = false
  const releases = new Set<string>()
  try {
    const running = (await fetchAppContainers(plan.app)).filter(
      (c) => c.state === 'running',
    )
    for (const c of running) {
      if (c.unavailable.includes('live_inspect')) return 'unreadable'
      // Without a live inspect, mounts are only what the app declares.
      if (c.unavailable.includes('health')) return 'hidden'
      releases.add(c.name.replace(REPLICA_SUFFIX, ''))
    }
    for (const c of running) {
      const mounts = (volume: string) =>
        c.mounts.some(
          (m) =>
            m.source === appVolumePrefix(plan.app) + volume &&
            m.target === plan.path,
        )
      if (mounts(plan.from)) onOld = true
      else if (mounts(plan.to)) {
        const health = c.health?.status ?? ''
        if (!['', 'none', 'healthy'].includes(health)) return 'waiting'
        ready = true
      }
    }
  } catch (err) {
    return unsupported(err) ? 'hidden' : 'unreadable'
  }
  if (!ready) return 'waiting'
  if (onOld && !(await previousHeld(plan.app, heldBefore, releases.size))) {
    return 'waiting'
  }
  return 'moved'
}

async function appReady(app: string): Promise<boolean> {
  try {
    const { conditions } = await fetchAppStatus(app)
    return !conditions.some((c) => c.Type === 'Ready' && c.Status !== 'True')
  } catch (err) {
    return unsupported(err)
  }
}

/**
 * Waits until the restart serves, a ready container mounts plan.to and none
 * still serves on plan.from. Resolves to false when the mounts cannot be seen.
 */
async function waitForRollout(
  plan: VolumeSwitchPlan,
  start: RolloutStart,
): Promise<boolean> {
  const deadline = Date.now() + ROLLOUT_LIMIT_MS
  const { app, to } = plan
  const id = await latestDeployId(app)
  if (id === start.deployId) throw new VolumeSwitchError('notStarted', { to })
  let healthy = false
  for (;;) {
    let seen: MountsSeen = 'waiting'
    if (!healthy) {
      const deploy = await fetchDeploy(app, id).catch((err: unknown) => {
        if (refusedByServer(err)) throw err
        return undefined
      })
      healthy = deploy?.outcome === 'healthy'
      if (deploy?.outcome && !healthy && deploy.outcome !== 'in_progress') {
        const cause = new Error(deploy.outcome_reason ?? deploy.outcome)
        throw new VolumeSwitchError('notStarted', { to, cause })
      }
    }
    if (healthy) {
      seen = await lookAtMounts(plan, start.heldUntil)
      if ((seen === 'moved' || seen === 'hidden') && (await appReady(app))) {
        return seen === 'moved'
      }
    }
    if (Date.now() >= deadline) {
      // The deploy is healthy and nothing contradicts it, the mounts just could not be read.
      if (seen === 'unreadable') return false
      throw new VolumeSwitchError('timeout', { to })
    }
    await new Promise((resolve) => setTimeout(resolve, POLL_MS))
  }
}

/** Renames only the switched entry, so a volume edit made meanwhile is kept. */
async function putVolumeBack({ app, from, to }: VolumeSwitchPlan) {
  const volumes = (await fetchApp(app)).volumes ?? []
  if (volumes.some((v) => v.name === to)) {
    await putVolumes(
      app,
      volumes.map((v) => (v.name === to ? { ...v, name: from } : v)),
    )
  } else if (!volumes.some((v) => v.name === from)) {
    throw new VolumeSwitchError('changed')
  }
}

/** Puts the volume and its schedule back after cause and returns what to report. */
async function undoSwitch(
  plan: VolumeSwitchPlan,
  cause: unknown,
  restart: boolean,
  scheduleWasActive: boolean,
): Promise<VolumeSwitchError> {
  const { app, from, to } = plan
  const details: SwitchErrorDetails = { from, to, cause }
  try {
    await putVolumeBack(plan)
  } catch {
    if (scheduleWasActive) details.paused = from
    return new VolumeSwitchError('halfway', details)
  }
  let reason: SwitchRefusal = 'undone'
  if (restart) {
    await restartApp(app).catch(() => {
      reason = 'restartNeeded'
    })
  }
  if (scheduleWasActive) await resumeOldSchedule(plan, details)
  return new VolumeSwitchError(reason, details)
}

/** Starts the old volume's schedule again, or notes in details that it is still paused. */
async function resumeOldSchedule(
  { app, from }: VolumeSwitchPlan,
  details: SwitchErrorDetails,
) {
  await setPaused(app, from, false).catch(() => {
    details.paused = from
  })
}

/** Reads the app and refuses when it no longer matches what the user confirmed. */
async function fetchUnchanged(plan: VolumeSwitchPlan): Promise<AppDetail> {
  const now = await fetchApp(plan.app)
  if (
    (now.node_id ?? '') !== plan.nodeId ||
    !sameVolumes(now.volumes ?? [], plan.before)
  ) {
    throw new VolumeSwitchError('changed')
  }
  refuseUnsafe(now)
  return now
}

/**
 * Mounts plan.to in place of plan.from, restarts the app and waits until it runs
 * on it. Refuses when the app no longer matches the plan; any later failure puts
 * the old volume and its backup schedule back.
 */
export async function runVolumeSwitch(
  plan: VolumeSwitchPlan,
): Promise<VolumeSwitchResult> {
  const { app, from } = plan
  const now = await fetchUnchanged(plan)
  const name = appVolumePrefix(app) + plan.to
  if (!(await onAppServer(now, name))) {
    throw new VolumeSwitchError('missing', { name })
  }
  await refusePending(app)
  // Only this route refuses a protected environment. It runs before the swap, so a refusal changes nothing.
  await applyPending(app)
  const start: RolloutStart = {
    deployId: await latestDeployId(app),
    heldUntil: now.previous_release_held_until,
  }
  const schedule: Schedule = await fetchVolumeBackupSchedule(app, from)
  const active = !!schedule.schedule && !schedule.paused

  // The restart is always asked for: the server may not see a volume change as pending.
  let mayRunOnNew = false
  let verified: boolean
  try {
    // The schedule of a detached volume cannot be reached and would fail every run, so pause it first.
    if (active) await setPaused(app, from, true)
    // The write replaces the whole list, so look again right before it.
    await fetchUnchanged(plan)
  } catch (err) {
    if (!active) throw err
    const known = err instanceof VolumeSwitchError
    const details = known ? { ...err.details } : { from, cause: err }
    await resumeOldSchedule(plan, details)
    throw new VolumeSwitchError(known ? err.reason : 'undone', details)
  }
  try {
    await putVolumes(app, volumesAfter(plan))
    await restartApp(app).catch((err: unknown) => {
      mayRunOnNew = !refusedByServer(err)
      throw err
    })
    mayRunOnNew = true
    verified = await waitForRollout(plan, start)
  } catch (err) {
    throw await undoSwitch(plan, err, mayRunOnNew, active)
  }

  const scheduleMoved = await moveSchedule(plan, schedule).then(
    () => true,
    () => false,
  )
  return {
    scheduleMoved,
    schedulePaused: !plan.back && !!schedule.schedule && !active,
    resumeSchedule: active,
    verified,
  }
}

// ref: 7039f54b1d63

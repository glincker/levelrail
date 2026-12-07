// Turns a deploy's trace steps, build stages and derived state into the stage
// rail and headline outcome of the deploy page. Pure, so it is easy to test.
import type {
  DeployStepEvent,
  DeployStepStatus,
} from '../hooks/useDeployStepStream'
import type { LogLine } from '../hooks/useLogStream'
import { isBuildStepKey, type BuildStage, stageDurationMs } from './buildStages'
import type { DeployPhase } from './deployState'
import { isTraceStep } from './deployTrace'

export type RailStageId =
  | 'build'
  | 'compose'
  | 'image'
  | 'prepare'
  | 'container'
  | 'readiness'
  | 'cutover'
  | 'summary'

export type RailStatus =
  'done' | 'running' | 'failed' | 'warning' | 'skipped' | 'pending' | 'canceled'

export interface RailStage {
  id: RailStageId
  status: RailStatus
  durationMs: number | null
  events: DeployStepEvent[]
}

export type DeployOutcome =
  | 'deploying'
  | 'live'
  | 'published'
  | 'deployed'
  | 'failed'
  | 'canceled'
  | 'superseded'
  | 'queued'
  | 'held'
  | 'approval'
  | 'built'

export interface DeployRail {
  stages: RailStage[]
  outcome: DeployOutcome
  failedStage: RailStageId | null
  /** Whole run, first step to last; null when nothing has been timed. */
  totalMs: number | null
}

// Step kinds shown folded under a count, since a deploy can have dozens.
export const FOLDED_STEPS: ReadonlySet<string> = new Set([
  'image_pull_layer',
  'readiness_probe',
  'docker_event',
])

const TRACE_GROUPS: Record<string, RailStageId> = {
  compose_parse: 'compose',
  compose_plan: 'compose',
  compose_service: 'compose',
  depends_on: 'compose',
  resolve_digest: 'image',
  registry_auth: 'image',
  image_pull: 'image',
  image_pull_layer: 'image',
  image_inspect: 'image',
  config_validate: 'prepare',
  ensure_network: 'prepare',
  ensure_volume: 'prepare',
  container_create: 'container',
  container_start: 'container',
  docker_event: 'container',
  readiness_probe: 'readiness',
  readiness_gate: 'readiness',
  stability_gate: 'readiness',
  cutover: 'cutover',
  drain_old: 'cutover',
  retain_image: 'cutover',
}

const ORDER: RailStageId[] = [
  'build',
  'compose',
  'image',
  'prepare',
  'container',
  'readiness',
  'cutover',
  'summary',
]

// Shown as not started while a container deploy is unfinished or broke early.
const EXPECTED: RailStageId[] = [
  'image',
  'prepare',
  'container',
  'readiness',
  'cutover',
]

const SUMMARY_STEP = 'deploy_summary'

export function railStageOfStep(step: string): RailStageId {
  return TRACE_GROUPS[step] ?? 'summary'
}

function time(iso?: string): number | null {
  if (!iso) return null
  const t = Date.parse(iso)
  return Number.isFinite(t) ? t : null
}

function span(
  events: DeployStepEvent[],
  nowMs: number,
): [number, number] | null {
  let start = Infinity
  let end = -Infinity
  for (const e of events) {
    const s = time(e.started_at)
    if (s === null) continue
    start = Math.min(start, s)
    const f =
      e.status === 'running'
        ? nowMs
        : (time(e.ended_at) ?? s + (e.duration_ms ?? 0))
    end = Math.max(end, f)
  }
  return start === Infinity ? null : [start, Math.max(start, end)]
}

function traceStatus(events: DeployStepEvent[]): RailStatus {
  // A failed probe before a passing gate is a retry, not a failed stage.
  const main = events.filter((e) => !FOLDED_STEPS.has(e.step))
  const rows = main.length > 0 ? main : events
  const has = (s: DeployStepStatus) => rows.some((e) => e.status === s)
  if (has('failed')) return 'failed'
  if (has('running')) return 'running'
  if (has('warning')) return 'warning'
  if (has('done')) return 'done'
  return 'skipped'
}

function buildStageFrom(
  steps: DeployStepEvent[],
  buildStages: BuildStage[],
  nowMs: number,
): RailStage | null {
  if (buildStages.length > 0) {
    const events = buildStages.map<DeployStepEvent>((s) => ({
      step: `build:${s.stage}`,
      status: s.status,
      timestamp: s.started_at,
      started_at: s.started_at,
      ended_at: s.ended_at,
      duration_ms: stageDurationMs(s, nowMs),
    }))
    const range = span(events, nowMs)
    return {
      id: 'build',
      status: traceStatus(events),
      durationMs: range ? range[1] - range[0] : null,
      events,
    }
  }
  const coarse = steps.filter((s) => !isTraceStep(s) && s.step !== 'failed')
  if (coarse.length === 0) return null
  const failed = steps.some((s) => s.step === 'failed')
  const status = traceStatus(coarse)
  return {
    id: 'build',
    status: failed && status !== 'done' ? 'failed' : status,
    durationMs: null,
    events: coarse,
  }
}

export interface DeployRailInput {
  steps: DeployStepEvent[]
  buildStages: BuildStage[]
  phase: DeployPhase
  isStatic: boolean
  isLatestAttempt: boolean
  /** The release failed after cutover, so the failure is a runtime one. */
  postDeploy?: boolean
  /** The log has build output even though no build stage was reported. */
  hasBuildOutput: boolean
  startedAt: string
  finishedAt?: string
  nowMs: number
}

function outcomeOf(
  input: DeployRailInput,
  trace: DeployStepEvent[],
  anyFailed: boolean,
): DeployOutcome {
  const { phase } = input
  if (phase === 'canceled' || phase === 'superseded' || phase === 'held') {
    return phase
  }
  if (phase === 'awaiting_approval') return 'approval'
  if (phase === 'queued') return 'queued'
  if (phase === 'failed' || phase === 'rollout_failed') return 'failed'
  const summary = trace.find((e) => e.step === SUMMARY_STEP)
  const moving = trace.some((e) => e.status === 'running')
  if (summary?.status === 'failed') return 'failed'
  if (phase === 'building') return 'deploying'
  // The trace outranks reconcile conditions, which can describe the previous run.
  if (summary?.status === 'done') {
    if (phase === 'untracked') return 'deployed'
    return input.isStatic ? 'published' : 'live'
  }
  if (input.isLatestAttempt && moving) return 'deploying'
  if (phase === 'rolling_out') return 'deploying'
  if (phase === 'live') return input.isStatic ? 'published' : 'live'
  if (anyFailed) return 'failed'
  return trace.some((e) => e.step === 'cutover' && e.status === 'done')
    ? 'deployed'
    : 'built'
}

function failedFallback(
  stages: RailStage[],
  phase: DeployPhase,
): RailStage | undefined {
  const moving = stages.find((s) => s.status === 'running')
  if (moving) return moving
  if (phase === 'rollout_failed') {
    return stages.find((s) => s.id === 'readiness') ?? stages.at(-1)
  }
  return (
    stages.find((s) => s.id === 'build') ??
    stages.find((s) => s.status === 'pending') ??
    stages.at(-1)
  )
}

export function buildDeployRail(input: DeployRailInput): DeployRail {
  const { steps, nowMs, phase } = input
  const trace = steps.filter((s) => isTraceStep(s) && !isBuildStepKey(s.key))
  const grouped = new Map<RailStageId, DeployStepEvent[]>()
  for (const e of trace) {
    if (e.step === SUMMARY_STEP) continue
    const id = railStageOfStep(e.step)
    grouped.set(id, [...(grouped.get(id) ?? []), e])
  }

  const byId = new Map<RailStageId, RailStage>()
  for (const [id, events] of grouped) {
    const range = span(events, nowMs)
    byId.set(id, {
      id,
      status: traceStatus(events),
      durationMs: range ? range[1] - range[0] : null,
      events,
    })
  }
  const build = buildStageFrom(steps, input.buildStages, nowMs)
  if (build) byId.set('build', build)
  else if (input.hasBuildOutput) {
    byId.set('build', {
      id: 'build',
      status: phase === 'building' ? 'running' : 'done',
      durationMs: null,
      events: [],
    })
  }

  const anyFailed = [...byId.values()].some((s) => s.status === 'failed')
  const outcome = outcomeOf(input, trace, anyFailed)

  const unfinished =
    outcome === 'deploying' || outcome === 'failed' || outcome === 'canceled'
  if (unfinished && !input.isStatic && byId.size > 0) {
    for (const id of EXPECTED) {
      if (!byId.has(id)) {
        byId.set(id, { id, status: 'pending', durationMs: null, events: [] })
      }
    }
  }

  const stages = ORDER.flatMap((id) => {
    const s = byId.get(id)
    return s ? [s] : []
  }).map((s) => {
    if (s.status !== 'running' || outcome === 'deploying') return s
    const settled: RailStatus =
      outcome === 'canceled'
        ? 'canceled'
        : outcome === 'failed'
          ? 'failed'
          : 'done'
    return { ...s, status: settled }
  })

  let failed = stages.find((s) => s.status === 'failed')
  const runtime = input.postDeploy === true && outcome === 'failed'
  if (runtime) {
    failed = stages.find((s) => s.id === 'readiness')
    if (failed) failed.status = 'failed'
  } else if (!failed && outcome === 'failed') {
    failed = failedFallback(stages, phase)
    if (failed) failed.status = 'failed'
  }

  return {
    stages,
    outcome,
    failedStage: failed?.id ?? (runtime ? 'readiness' : null),
    totalMs: totalMs(input, trace, build, outcome),
  }
}

function totalMs(
  input: DeployRailInput,
  trace: DeployStepEvent[],
  build: RailStage | null,
  outcome: DeployOutcome,
): number | null {
  if (outcome === 'queued' || outcome === 'held' || outcome === 'approval') {
    return null
  }
  const start = time(input.startedAt)
  if (start === null) return null
  const range = span([...trace, ...(build?.events ?? [])], input.nowMs)
  const first = Math.min(start, range?.[0] ?? start)
  if (outcome === 'deploying') return Math.max(0, input.nowMs - first)
  const end = Math.max(time(input.finishedAt) ?? first, range?.[1] ?? first)
  return end > first ? end - first : null
}

/** The stage shown first: broken, else moving, else the last that did anything. */
export function defaultRailStage(rail: DeployRail): RailStageId | null {
  const pick =
    rail.stages.find((s) => s.id === rail.failedStage) ??
    rail.stages.find((s) => s.status === 'running') ??
    [...rail.stages].reverse().find((s) => s.status !== 'pending') ??
    rail.stages.at(-1)
  return pick?.id ?? null
}

const TRACE_LINE = /^\[trace\] ([a-z_]+)/

export function isTraceLine(line: string): boolean {
  return TRACE_LINE.test(line)
}

/** A stage's own log lines. Untagged output belongs to the build, else the failure. */
export function stageLogLines(
  lines: LogLine[],
  stage: RailStageId,
  rail: DeployRail,
): LogLine[] {
  const hasBuild = rail.stages.some((s) => s.id === 'build')
  const untagged = hasBuild ? 'build' : rail.failedStage
  return lines.filter((l) => {
    const step = TRACE_LINE.exec(l.line)?.[1]
    if (!step) return stage === untagged
    if (step.startsWith('build')) return stage === 'build'
    return railStageOfStep(step) === stage
  })
}

const SIZE = /^(\d+(?:\.\d+)? (?:B|KiB|MiB|GiB|TiB))\b/

/** Image size as the inspect step reported it, or null. */
export function imageSizeFromSteps(steps: DeployStepEvent[]): string | null {
  for (const e of steps) {
    if (e.step !== 'image_inspect') continue
    const m = SIZE.exec(e.detail ?? '')
    if (m) return m[1] ?? null
  }
  return null
}

export function formatStepDuration(ms: number): string {
  if (ms < 1000) return `${Math.round(ms)} ms`
  if (ms < 60_000) return `${(ms / 1000).toFixed(1)} s`
  return `${Math.floor(ms / 60_000)} m ${Math.round((ms % 60_000) / 1000)} s`
}

// ref: 258586aaff80

// One health verdict (state, evidence, since) for the header badge and the Health page.
import type { AppStatus } from '../queries/appStatus'
import type { TimelineEntry } from '../queries/appTimeline'
import type { ReconcileCondition } from '../types/deploy'
import type { AppHealthExplain } from '../types/healthExplain'
import type { AppHealthScore } from '../types/healthScore'
import { isAwaitingReadiness, summarizeAppStatus } from './appStatus'

export type VerdictState =
  'asleep' | 'stopped' | 'failing' | 'degraded' | 'healthy' | 'unknown'

export type VerdictLabel =
  | Exclude<VerdictState, 'unknown'>
  | 'nodeOffline'
  | 'notDeployed'
  | 'reconciling'
  | 'noStatus'

export type VerdictFact =
  | { kind: 'probe'; target: string; code?: number; error?: string }
  | { kind: 'crashloop' }
  | { kind: 'restarts'; count: number; window: 'day' | 'container' }
  | { kind: 'afterDeploy'; deployId: string }
  | { kind: 'deployFailed' }
  | { kind: 'condition'; text: string }
  | { kind: 'log'; line: string }
  | { kind: 'lastDeploy'; at: string }
  | { kind: 'advice'; count: number }

export interface HealthVerdict {
  state: VerdictState
  label: VerdictLabel
  since?: string
  facts: VerdictFact[]
}

export interface VerdictInput {
  conditions: ReconcileCondition[]
  asleep?: boolean
  asleepSince?: string
  explain?: AppHealthExplain
  score?: AppHealthScore
  status?: AppStatus
  timeline?: TimelineEntry[] | null
  /** Times of the container restarts recorded in the last 24 hours. */
  restartTimes?: string[]
}

const MAX_FACTS = 3

const UNKNOWN_LABEL: Record<string, VerdictLabel> = {
  'Not deployed': 'notDeployed',
  'No status yet': 'noStatus',
  Reconciling: 'reconciling',
}

function earliest(values: (string | undefined)[]): string | undefined {
  return values
    .filter(
      (v): v is string => Boolean(v) && !Number.isNaN(Date.parse(v ?? '')),
    )
    .sort((a, b) => Date.parse(a) - Date.parse(b))[0]
}

function troubleSince(
  input: VerdictInput,
  deployFailed: boolean,
): string | undefined {
  const check = input.explain?.failing_check?.since
  if (check) return check
  const condition = earliest(
    input.conditions
      .filter((c) => c.Status === 'False')
      .map((c) => c.LastTransitionTime),
  )
  if (condition) return condition
  if (deployFailed) return input.explain?.last_deploy?.started_at
  return earliest(input.restartTimes ?? [])
}

function healthySince(input: VerdictInput): string | undefined {
  const marks = [
    input.explain?.last_deploy?.started_at,
    ...(input.timeline ?? [])
      .filter((e) => e.kind === 'woke' || e.kind === 'restart')
      .map((e) => e.at),
  ]
  const known = marks.filter((v): v is string => Boolean(v))
  return known.sort((a, b) => Date.parse(b) - Date.parse(a))[0]
}

// Recorded restarts have a known period; otherwise it is the container's own counter.
export function restartFact(
  input: Pick<VerdictInput, 'explain' | 'status' | 'restartTimes'>,
): Extract<VerdictFact, { kind: 'restarts' }> | null {
  const recorded = input.restartTimes?.length ?? 0
  if (recorded > 0) {
    return { kind: 'restarts', count: recorded, window: 'day' }
  }
  const count = Math.max(
    input.explain?.restarts ?? 0,
    input.status?.backoff?.restarts ?? 0,
  )
  return count > 0 ? { kind: 'restarts', count, window: 'container' } : null
}

function troubleFacts(
  input: VerdictInput,
  since: string | undefined,
): VerdictFact[] {
  const { explain, status, conditions } = input
  const facts: VerdictFact[] = []
  const check = explain?.failing_check
  if (check) {
    facts.push({
      kind: 'probe',
      target: check.target,
      code: check.status_code || undefined,
      error: check.error,
    })
  }
  if (explain?.crashloop || status?.backoff) facts.push({ kind: 'crashloop' })
  const restarts = restartFact(input)
  if (restarts) facts.push(restarts)
  const deploy = explain?.last_deploy
  if (deploy?.status === 'failed') facts.push({ kind: 'deployFailed' })
  else if (
    deploy &&
    since &&
    Date.parse(since) >= Date.parse(deploy.started_at)
  )
    facts.push({ kind: 'afterDeploy', deployId: deploy.id })
  const bad = conditions.find((c) => c.Status === 'False')
  if (bad && facts.length === 0) {
    facts.push({ kind: 'condition', text: bad.Message || bad.Reason })
  }
  if (explain?.log_error) {
    facts.push({ kind: 'log', line: explain.log_error })
  }
  const failed = input.score?.categories.find((c) => c.status === 'fail')
  if (failed && facts.length === 0) {
    facts.push({ kind: 'condition', text: `${failed.label}: ${failed.reason}` })
  }
  return facts.slice(0, MAX_FACTS)
}

// Worst of: asleep and stopped are neutral, then failing, degraded, healthy, unknown.
export function healthVerdict(input: VerdictInput): HealthVerdict {
  const { explain, score, status, asleep = false } = input
  if (asleep) {
    return {
      state: 'asleep',
      label: 'asleep',
      since: input.asleepSince,
      facts: [],
    }
  }
  const summary = summarizeAppStatus(input.conditions).label
  if (summary === 'Stopped') {
    return { state: 'stopped', label: 'stopped', facts: [] }
  }

  if (
    isAwaitingReadiness(input.conditions, status?.outcome) &&
    !explain?.crashloop &&
    !status?.backoff
  ) {
    return { state: 'unknown', label: 'reconciling', facts: [] }
  }

  const deployFailed = explain?.last_deploy?.status === 'failed'
  const serving = summary === 'Healthy'
  // A failed deploy or its probe behind a release that still serves is degraded, not down.
  const failing =
    summary === 'Node offline' ||
    Boolean(explain?.crashloop || status?.backoff) ||
    (!serving &&
      Boolean(explain?.failing_check || explain?.state === 'failing'))
  const degraded =
    Boolean(explain?.failing_check) ||
    explain?.state === 'degraded' ||
    explain?.state === 'failing' ||
    summary === 'Attention needed' ||
    score?.status === 'fail'

  if (failing || degraded) {
    const since = troubleSince(input, deployFailed)
    const state = failing ? 'failing' : 'degraded'
    return {
      state,
      label: summary === 'Node offline' ? 'nodeOffline' : state,
      since,
      facts: troubleFacts(input, since),
    }
  }

  if (serving) {
    const facts: VerdictFact[] = []
    const deploy = explain?.last_deploy
    if (deploy) facts.push({ kind: 'lastDeploy', at: deploy.started_at })
    const advice = score?.categories.filter((c) => c.status === 'warn').length
    if (advice) facts.push({ kind: 'advice', count: advice })
    return {
      state: 'healthy',
      label: 'healthy',
      since: healthySince(input),
      facts,
    }
  }

  return {
    state: 'unknown',
    label: UNKNOWN_LABEL[summary] ?? 'noStatus',
    facts: [],
  }
}

// ref: 0caf8024d3be

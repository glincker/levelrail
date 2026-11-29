import type {
  PipelineCacheInfo,
  PipelineCacheState,
  PipelineJob,
  PipelineRun,
  PipelineStageView,
  PipelineStatus,
} from '../types/pipelines'

// Typed SSE events on pipeline-runs/{id}/logs/stream (status, stage, cache,
// end). Log lines are the unnamed default event and are not handled here.

export type PipelineStreamEvent =
  | { type: 'run'; status: PipelineStatus; reason?: string }
  | { type: 'job'; job: string; status: PipelineStatus; reason?: string }
  | {
      type: 'stage'
      job: string
      status: PipelineStatus
      stage?: string
      node?: string
      nodeWhy?: string
    }
  | { type: 'cache'; job: string; cache: PipelineCacheInfo }
  | { type: 'end'; status: PipelineStatus }

export interface LiveJob {
  status?: PipelineStatus
  reason?: string
  stage?: string
  node?: string
  nodeWhy?: string
  cache?: PipelineCacheInfo
}

export interface LiveRunState {
  runStatus?: PipelineStatus
  runReason?: string
  jobs: Record<string, LiveJob>
}

export const EMPTY_LIVE: LiveRunState = { jobs: {} }

const STATUSES: PipelineStatus[] = [
  'queued',
  'pending',
  'running',
  'waiting_approval',
  'succeeded',
  'failed',
  'cancelled',
  'skipped',
]
const CACHE_STATES: PipelineCacheState[] = ['hit', 'partial', 'miss', 'unknown']

function asStatus(v: unknown): PipelineStatus | undefined {
  return STATUSES.find((s) => s === v)
}

function str(v: unknown): string | undefined {
  return typeof v === 'string' && v !== '' ? v : undefined
}

function asCache(v: unknown): PipelineCacheInfo | undefined {
  if (typeof v !== 'object' || v === null) return undefined
  const o = v as Record<string, unknown>
  const state = CACHE_STATES.find((s) => s === o.state)
  if (!state) return undefined
  return {
    state,
    key: str(o.key),
    miss_step: str(o.miss_step),
    miss_cause: str(o.miss_cause),
    vertices: typeof o.vertices === 'number' ? o.vertices : undefined,
    cached: typeof o.cached === 'number' ? o.cached : undefined,
  }
}

// parsePipelineEvent turns one named SSE event into a typed one, or null for
// anything malformed or unknown so a newer server never breaks the page.
export function parsePipelineEvent(
  name: string,
  raw: string,
): PipelineStreamEvent | null {
  let data: unknown
  try {
    data = JSON.parse(raw)
  } catch {
    return null
  }
  if (typeof data !== 'object' || data === null) return null
  const o = data as Record<string, unknown>
  const status = asStatus(o.status)
  const job = str(o.job)
  if (name === 'status' && status) {
    if (o.scope === 'run') {
      return { type: 'run', status, reason: str(o.reason) }
    }
    if (o.scope === 'job' && job) {
      return { type: 'job', job, status, reason: str(o.reason) }
    }
    return null
  }
  if (name === 'stage' && status && job) {
    return {
      type: 'stage',
      job,
      status,
      stage: str(o.stage),
      node: str(o.node),
      nodeWhy: str(o.node_why),
    }
  }
  if (name === 'cache' && job) {
    const cache = asCache(o.cache)
    return cache ? { type: 'cache', job, cache } : null
  }
  if (name === 'end' && status) return { type: 'end', status }
  return null
}

function patchJob(
  state: LiveRunState,
  key: string,
  patch: LiveJob,
): LiveRunState {
  const defined = Object.fromEntries(
    Object.entries(patch).filter(([, v]) => v !== undefined),
  )
  return {
    ...state,
    jobs: { ...state.jobs, [key]: { ...state.jobs[key], ...defined } },
  }
}

export function reduceLive(
  state: LiveRunState,
  ev: PipelineStreamEvent,
): LiveRunState {
  switch (ev.type) {
    case 'run':
      return { ...state, runStatus: ev.status, runReason: ev.reason }
    case 'end':
      return { ...state, runStatus: ev.status }
    case 'job':
      return patchJob(state, ev.job, { status: ev.status, reason: ev.reason })
    case 'stage':
      return patchJob(state, ev.job, {
        status: ev.status,
        stage: ev.stage,
        node: ev.node,
        nodeWhy: ev.nodeWhy,
      })
    case 'cache':
      return patchJob(state, ev.job, { cache: ev.cache })
  }
}

// withLiveStatus overlays stream statuses on the polled run, so a change shows
// before the next poll lands.
export function withLiveStatus(
  run: PipelineRun,
  live: LiveRunState,
): PipelineRun {
  const jobs = run.jobs?.map((j): PipelineJob => {
    const l = live.jobs[j.key]
    if (!l?.status) return j
    return { ...j, status: l.status, reason: l.reason ?? j.reason }
  })
  return {
    ...run,
    status: live.runStatus ?? run.status,
    reason: live.runReason ?? run.reason,
    jobs,
  }
}

export interface JobMeta {
  stage?: string
  node?: string
  nodeWhy?: string
  cache?: PipelineCacheInfo
}

// jobMeta merges the run view's stage with what the stream said since.
export function jobMeta(
  stages: PipelineStageView[] | undefined,
  live: LiveRunState,
  key: string,
): JobMeta {
  const s = stages?.find((x) => x.key === key)
  const l = live.jobs[key]
  return {
    stage: l?.stage ?? s?.stage,
    node: l?.node ?? s?.node?.id,
    nodeWhy: l?.nodeWhy ?? s?.node?.why,
    cache: l?.cache ?? s?.cache,
  }
}

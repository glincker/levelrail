// Per-job retry and cancel, rerun of failed jobs, the step cache, and the
// run event stream (internal/api/pipelines_retry.go, pipelines_step_cache.go,
// pipelines_stream_events.go).

import { useQuery } from '@tanstack/react-query'
import type {
  PipelineStepCache,
  PipelineStepCacheCleared,
} from '../types/pipelines'
import { ApiError } from '../lib/apiError'
import { runUrl, type RunTarget } from '../lib/pipelineScope'
import { jsonInit, keyedRequest, pipelineKeys, requestJson } from './pipelines'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

interface PipelineJobsResult {
  status: string
  jobs?: string[]
}

function base(app: string): string {
  return `/api/v1/apps/${encodeURIComponent(app)}`
}

function runPath(app: string, id: string): string {
  return `${base(app)}/pipeline-runs/${encodeURIComponent(id)}`
}

export const pipelineCacheKey = (app: string) =>
  [...pipelineKeys.all(app), 'step-cache'] as const

// Stream url for typed events only: an unreachable `after` id skips the log
// replay, so this connection carries status, stage, cache and end events.
const NO_LOG_REPLAY_AFTER = Number.MAX_SAFE_INTEGER

export function pipelineEventsUrl(app: RunTarget, id: string): string {
  return `${runUrl(app, id)}/logs/stream?after=${NO_LOG_REPLAY_AFTER}`
}

export function useRetryPipelineJob(app: RunTarget, runId: string) {
  return useApiMutation({
    fn: (key: string) =>
      keyedRequest<PipelineJobsResult>(
        `${runUrl(app, runId)}/jobs/${encodeURIComponent(key)}/retry`,
        'retry pipeline job',
        jsonInit('POST'),
      ),
    invalidate: [pipelineKeys.all(app)],
  })
}

export function useCancelPipelineJob(app: RunTarget, runId: string) {
  return useApiMutation({
    fn: (key: string) =>
      requestJson<PipelineJobsResult>(
        `${runUrl(app, runId)}/jobs/${encodeURIComponent(key)}/cancel`,
        'cancel pipeline job',
        jsonInit('POST'),
      ),
    invalidate: [pipelineKeys.all(app)],
  })
}

export function useRerunFailedJobs(app: string, runId: string) {
  return useApiMutation({
    fn: () =>
      keyedRequest<PipelineJobsResult>(
        `${runPath(app, runId)}/rerun?failed=true`,
        'rerun failed jobs',
        jsonInit('POST'),
      ),
    invalidate: [pipelineKeys.all(app)],
  })
}

// A 404 or 501 means this server has no step cache, so the card hides.
export function usePipelineStepCache(app: string) {
  return useQuery({
    queryKey: pipelineCacheKey(app),
    queryFn: ({ signal }) =>
      requestJson<PipelineStepCache>(
        `${base(app)}/pipeline-cache`,
        'fetch pipeline cache',
        { signal: readSignal(signal) },
      ),
    retry: (count, err) =>
      !(
        err instanceof ApiError &&
        (err.status === 404 || err.status === 501)
      ) && count < 2,
  })
}

export function useClearPipelineStepCache(app: string) {
  return useApiMutation({
    fn: () =>
      requestJson<PipelineStepCacheCleared>(
        `${base(app)}/pipeline-cache`,
        'clear pipeline cache',
        { method: 'DELETE' },
      ),
    invalidate: [pipelineCacheKey(app)],
  })
}

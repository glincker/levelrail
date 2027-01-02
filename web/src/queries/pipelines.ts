// Query-key factory, fetchers, and hooks for the pipeline endpoints
// (internal/api/pipelines.go): definitions under /apps/{name}/pipelines,
// runs under /apps/{name}/pipeline-runs, plus POST /pipelines/validate.

import {
  keepPreviousData,
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import type {
  Pipeline,
  PipelineDefinitionGraphData,
  PipelineEditOp,
  PipelineEditResult,
  PipelineFiltersRequest,
  PipelineLogLine,
  PipelineRun,
  PipelineSaveRequest,
  PipelineStartRequest,
  PipelineStatus,
  PipelineSyncResult,
  PipelineSyncStatus,
  PipelineTriggerDecision,
  PipelineValidation,
} from '../types/pipelines'
import { appKeys } from './apps'
import { ownerKey, runUrl, type RunTarget } from '../lib/pipelineScope'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { readSignal } from '../lib/apiRequest'
import { withKeyedInit } from '../lib/idempotencyKey'

// Poll cadence while a run is in flight; settled state stops polling.
const POLL_2000_MS = 2000
const POLL_3000_MS = 3000

export const pipelineKeys = {
  all: (app: RunTarget) =>
    typeof app === 'string'
      ? ([...appKeys.detail(app), 'pipelines'] as const)
      : (['scoped-pipelines', ownerKey(app)] as const),
  list: (app: string) => [...pipelineKeys.all(app), 'list'] as const,
  detail: (app: string, name: string) =>
    [...pipelineKeys.all(app), 'detail', name] as const,
  runs: (app: string, pipeline?: string) =>
    [...pipelineKeys.all(app), 'runs', pipeline ?? ''] as const,
  run: (app: RunTarget, id: string) =>
    [...pipelineKeys.all(app), 'run', id] as const,
  logs: (app: RunTarget, id: string, job: string, step?: number) =>
    [...pipelineKeys.all(app), 'logs', id, job, step ?? 'all'] as const,
  sync: (app: string) => [...pipelineKeys.all(app), 'sync'] as const,
  triggers: (app: string) => [...pipelineKeys.all(app), 'triggers'] as const,
}

const TERMINAL: PipelineStatus[] = ['succeeded', 'failed', 'cancelled']

export function isTerminalStatus(status: PipelineStatus): boolean {
  return TERMINAL.includes(status)
}

function base(app: string): string {
  return `/api/v1/apps/${encodeURIComponent(app)}`
}

export async function requestJson<T>(
  url: string,
  what: string,
  init?: RequestInit,
): Promise<T> {
  const res = await fetch(url, init)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${what} failed: ${res.status}`),
    )
  }
  if (res.status === 204) {
    return undefined as T
  }
  return (await res.json()) as T
}

export function jsonInit(method: string, body?: unknown): RequestInit {
  return {
    method,
    headers: { 'Content-Type': 'application/json' },
    body: body === undefined ? undefined : JSON.stringify(body),
  }
}

// A POST that starts work: resent after no answer, it starts only once.
export function keyedRequest<T>(
  url: string,
  action: string,
  init: RequestInit,
): Promise<T> {
  return withKeyedInit(url, init, (keyed) => requestJson<T>(url, action, keyed))
}

export function pipelineListQueryOptions(app: string) {
  return queryOptions({
    queryKey: pipelineKeys.list(app),
    queryFn: ({ signal }) =>
      requestJson<Pipeline[]>(`${base(app)}/pipelines`, 'fetch pipelines', {
        signal: readSignal(signal),
      }),
  })
}

export function usePipelines(app: string) {
  return useQuery(pipelineListQueryOptions(app))
}

export function usePipeline(app: string, name: string) {
  return useQuery({
    queryKey: pipelineKeys.detail(app, name),
    queryFn: ({ signal }) =>
      requestJson<Pipeline>(
        `${base(app)}/pipelines/${encodeURIComponent(name)}`,
        'fetch pipeline',
        { signal: readSignal(signal) },
      ),
  })
}

export const PIPELINE_RUNS_PAGE = 50

export function usePipelineRuns(
  app: string,
  pipeline?: string,
  limit: number = PIPELINE_RUNS_PAGE,
) {
  const suffix = pipeline ? `&pipeline=${encodeURIComponent(pipeline)}` : ''
  return useQuery<PipelineRun[]>({
    queryKey:
      limit === PIPELINE_RUNS_PAGE
        ? pipelineKeys.runs(app, pipeline)
        : [...pipelineKeys.runs(app, pipeline), limit],
    placeholderData: (previous, last) =>
      last?.queryKey.includes(app) ? previous : undefined,
    queryFn: ({ signal }) =>
      requestJson<PipelineRun[]>(
        `${base(app)}/pipeline-runs?limit=${limit}${suffix}`,
        'fetch pipeline runs',
        { signal: readSignal(signal) },
      ),
    refetchInterval: (query) =>
      query.state.data?.some((r) => !isTerminalStatus(r.status))
        ? POLL_3000_MS
        : false,
  })
}

export function usePipelineRun(app: string, id: string) {
  return useQuery({
    queryKey: pipelineKeys.run(app, id),
    queryFn: ({ signal }) =>
      requestJson<PipelineRun>(
        `${base(app)}/pipeline-runs/${encodeURIComponent(id)}`,
        'fetch pipeline run',
        { signal: readSignal(signal) },
      ),
    refetchInterval: (query) =>
      query.state.data && isTerminalStatus(query.state.data.status)
        ? false
        : POLL_2000_MS,
  })
}

export function usePipelineRunLogs(
  app: RunTarget,
  id: string,
  job: string,
  live = false,
  step?: number,
) {
  const stepParam = step === undefined ? '' : `&step=${step}`
  return useQuery({
    refetchInterval: live ? POLL_2000_MS : false,
    queryKey: pipelineKeys.logs(app, id, job, step),
    queryFn: ({ signal }) =>
      requestJson<PipelineLogLine[]>(
        `${runUrl(app, id)}/logs?limit=5000&job=${encodeURIComponent(job)}${stepParam}`,
        'fetch pipeline logs',
        { signal: readSignal(signal) },
      ),
  })
}

export function pipelineLogStreamUrl(
  app: RunTarget,
  id: string,
  job: string,
): string {
  return `${runUrl(app, id)}/logs/stream?job=${encodeURIComponent(job)}`
}

// app lets the server warn about upstream pipeline names that do not exist.
export function useValidatePipeline(app?: string) {
  return useMutation({
    mutationFn: (yaml: string) =>
      requestJson<PipelineValidation>(
        '/api/v1/pipelines/validate',
        'validate pipeline',
        jsonInit('POST', { yaml, app }),
      ),
  })
}

const graphKey = (yaml: string) => ['pipeline-definition-graph', yaml]

export function useEditPipeline() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (req: { yaml: string; op: PipelineEditOp }) =>
      requestJson<PipelineEditResult>(
        '/api/v1/pipelines/edit',
        'edit pipeline',
        jsonInit('POST', { yaml: req.yaml, ops: [req.op] }),
      ),
    // The edit already returns the graph, so the designer need not refetch it.
    onSuccess: (res) => qc.setQueryData(graphKey(res.yaml), res.graph),
  })
}

export function usePipelineDefinitionGraph(yaml: string) {
  return useQuery({
    queryKey: graphKey(yaml),
    queryFn: async ({ signal }) => {
      const res = await requestJson<{ graph: PipelineDefinitionGraphData }>(
        '/api/v1/pipelines/graph',
        'read pipeline graph',
        { ...jsonInit('POST', { yaml }), signal },
      )
      return res.graph
    },
    enabled: yaml.trim() !== '',
    placeholderData: keepPreviousData,
    staleTime: Infinity,
    retry: false,
  })
}

export function useApplyPipelineFilters() {
  return useMutation({
    mutationFn: async (req: PipelineFiltersRequest) => {
      const res = await requestJson<{ yaml: string }>(
        '/api/v1/pipelines/filters',
        'apply pipeline filters',
        jsonInit('POST', req),
      )
      return res.yaml
    },
  })
}

export function useSavePipeline(app: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({
      existing,
      req,
    }: {
      existing?: string
      req: PipelineSaveRequest
    }) =>
      existing
        ? requestJson<Pipeline>(
            `${base(app)}/pipelines/${encodeURIComponent(existing)}`,
            'save pipeline',
            jsonInit('PUT', req),
          )
        : requestJson<Pipeline>(
            `${base(app)}/pipelines`,
            'create pipeline',
            jsonInit('POST', req),
          ),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: pipelineKeys.all(app) })
    },
  })
}

export function useDeletePipeline(app: string) {
  const qc = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: (name: string) =>
      requestJson<void>(
        `${base(app)}/pipelines/${encodeURIComponent(name)}`,
        'delete pipeline',
        { method: 'DELETE' },
      ),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: pipelineKeys.all(app) })
    },
  })
}

export function useStartPipelineRun(app: string) {
  const qc = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: ({ name, req }: { name: string; req: PipelineStartRequest }) =>
      keyedRequest<PipelineRun>(
        `${base(app)}/pipelines/${encodeURIComponent(name)}/runs`,
        'start pipeline run',
        jsonInit('POST', req),
      ),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: pipelineKeys.all(app) })
    },
  })
}

export function useCancelPipelineRun(app: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) =>
      requestJson<unknown>(
        `${base(app)}/pipeline-runs/${encodeURIComponent(id)}/cancel`,
        'cancel pipeline run',
        { method: 'POST' },
      ),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: pipelineKeys.all(app) })
    },
  })
}

export function useRerunPipelineRun(app: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) =>
      keyedRequest<PipelineRun>(
        `${base(app)}/pipeline-runs/${encodeURIComponent(id)}/rerun`,
        'rerun pipeline',
        { method: 'POST' },
      ),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: pipelineKeys.all(app) })
    },
  })
}

export function useDecidePipelineApproval(app: string, runId: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({
      approvalId,
      decision,
      comment,
    }: {
      approvalId: number
      decision: 'approved' | 'rejected'
      comment?: string
    }) =>
      requestJson<unknown>(
        `${base(app)}/pipeline-runs/${encodeURIComponent(runId)}/approvals/${approvalId}`,
        'decide approval',
        jsonInit('POST', { decision, comment: comment ?? '' }),
      ),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: pipelineKeys.run(app, runId) })
    },
  })
}

export function usePipelineSync(app: string) {
  return useQuery({
    queryKey: pipelineKeys.sync(app),
    queryFn: ({ signal }) =>
      requestJson<PipelineSyncStatus>(
        `${base(app)}/pipeline-sync`,
        'fetch pipeline sync',
        { signal: readSignal(signal) },
      ),
    retry: false,
  })
}

export function useSetPipelineRepoTruth(app: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (repoIsTruth: boolean) =>
      requestJson<PipelineSyncStatus>(
        `${base(app)}/pipeline-sync`,
        'save pipeline sync settings',
        jsonInit('PUT', { repo_is_truth: repoIsTruth }),
      ),
    onSuccess: (status) => {
      qc.setQueryData(pipelineKeys.sync(app), status)
    },
  })
}

export function useRunPipelineSync(app: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: () =>
      requestJson<PipelineSyncResult>(
        `${base(app)}/pipeline-sync`,
        'sync pipelines',
        { method: 'POST' },
      ),
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: pipelineKeys.all(app) })
    },
  })
}

export function usePipelineTriggers(app: string) {
  return useQuery({
    queryKey: pipelineKeys.triggers(app),
    queryFn: ({ signal }) =>
      requestJson<PipelineTriggerDecision[]>(
        `${base(app)}/pipeline-triggers?limit=30`,
        'fetch pipeline triggers',
        { signal: readSignal(signal) },
      ),
  })
}

export function useDecidePipelineRunHold(app: RunTarget, runId: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (decision: 'approved' | 'rejected') =>
      requestJson<unknown>(
        `${runUrl(app, runId)}/hold`,
        'decide held run',
        jsonInit('POST', { decision }),
      ),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: pipelineKeys.all(app) })
    },
  })
}

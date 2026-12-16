// Instance and project scoped pipelines (internal/api/routes_pipelines_scoped.go).

import { useQueries, useQuery } from '@tanstack/react-query'
import {
  ownerKey,
  ownerPipelinesUrl,
  ownerRunsUrl,
  type PipelineOwner,
} from '../lib/pipelineScope'
import type {
  Pipeline,
  PipelineLogLine,
  PipelineRun,
  PipelineSaveRequest,
  PipelineStartRequest,
} from '../types/pipelines'
import { isTerminalStatus, jsonInit, requestJson } from './pipelines'
import { useApiMutation } from './useApiMutation'

export const scopedPipelineKeys = {
  all: ['scoped-pipelines'] as const,
  owner: (o: PipelineOwner) =>
    [...scopedPipelineKeys.all, ownerKey(o)] as const,
  list: (o: PipelineOwner) => [...scopedPipelineKeys.owner(o), 'list'] as const,
  runs: (o: PipelineOwner) => [...scopedPipelineKeys.owner(o), 'runs'] as const,
  run: (o: PipelineOwner, id: string) =>
    [...scopedPipelineKeys.owner(o), 'run', id] as const,
  logs: (o: PipelineOwner, id: string, job: string) =>
    [...scopedPipelineKeys.owner(o), 'logs', id, job] as const,
}

const POLL_MS = 3000
const RECENT_RUNS = 10

function active(runs: { status: PipelineRun['status'] }[]): boolean {
  return runs.some((r) => !isTerminalStatus(r.status))
}

export interface OwnedPipeline {
  owner: PipelineOwner
  pipeline: Pipeline
}

export function useScopedPipelines(owners: PipelineOwner[]) {
  return useQueries({
    queries: owners.map((owner) => ({
      queryKey: scopedPipelineKeys.list(owner),
      queryFn: () =>
        requestJson<Pipeline[]>(
          ownerPipelinesUrl(owner),
          'fetch scoped pipelines',
        ),
      refetchInterval: (query: { state: { data?: Pipeline[] } }) =>
        active((query.state.data ?? []).flatMap((p) => p.last_run ?? []))
          ? POLL_MS
          : false,
    })),
    combine: (results) => ({
      items: results.flatMap((r, i): OwnedPipeline[] => {
        const owner = owners[i]
        return owner
          ? (r.data ?? []).map((pipeline) => ({ owner, pipeline }))
          : []
      }),
      isLoading: results.some((r) => r.isLoading),
      error: results.find((r) => r.error)?.error ?? null,
    }),
  })
}

export function useScopedPipeline(owner: PipelineOwner, name: string) {
  return useQuery({
    queryKey: [...scopedPipelineKeys.owner(owner), 'one', name],
    queryFn: () =>
      requestJson<Pipeline>(
        `${ownerPipelinesUrl(owner)}/${encodeURIComponent(name)}`,
        'fetch pipeline',
      ),
  })
}

export function useScopedRuns(owners: PipelineOwner[]) {
  return useQueries({
    queries: owners.map((owner) => ({
      queryKey: scopedPipelineKeys.runs(owner),
      queryFn: () =>
        requestJson<PipelineRun[]>(
          `${ownerRunsUrl(owner)}?limit=${RECENT_RUNS}`,
          'fetch scoped runs',
        ),
      refetchInterval: (query: { state: { data?: PipelineRun[] } }) =>
        active(query.state.data ?? []) ? POLL_MS : false,
    })),
    combine: (results) =>
      results.flatMap((r, i) => {
        const owner = owners[i]
        return owner ? (r.data ?? []).map((run) => ({ owner, run })) : []
      }),
  })
}

export function useScopedRun(owner: PipelineOwner, id: string) {
  return useQuery({
    queryKey: scopedPipelineKeys.run(owner, id),
    queryFn: () =>
      requestJson<PipelineRun>(
        `${ownerRunsUrl(owner)}/${encodeURIComponent(id)}`,
        'fetch pipeline run',
      ),
    refetchInterval: (query) =>
      query.state.data && isTerminalStatus(query.state.data.status)
        ? false
        : POLL_MS,
  })
}

export function useScopedRunLogs(
  owner: PipelineOwner,
  id: string,
  job: string,
  live: boolean,
) {
  return useQuery({
    queryKey: scopedPipelineKeys.logs(owner, id, job),
    queryFn: () =>
      requestJson<PipelineLogLine[]>(
        `${ownerRunsUrl(owner)}/${encodeURIComponent(id)}/logs?limit=1000&job=${encodeURIComponent(job)}`,
        'fetch pipeline logs',
      ),
    refetchInterval: live ? POLL_MS : false,
  })
}

const invalidate = [scopedPipelineKeys.all]

export function useCreateScopedPipeline() {
  return useApiMutation({
    meta: { errorToast: false },
    fn: ({ owner, req }: { owner: PipelineOwner; req: PipelineSaveRequest }) =>
      requestJson<Pipeline>(
        ownerPipelinesUrl(owner),
        'create pipeline',
        jsonInit('POST', req),
      ),
    invalidate,
  })
}

export function useUpdateScopedPipeline() {
  return useApiMutation({
    meta: { errorToast: false },
    fn: ({
      owner,
      name,
      yaml,
    }: {
      owner: PipelineOwner
      name: string
      yaml: string
    }) =>
      requestJson<Pipeline>(
        `${ownerPipelinesUrl(owner)}/${encodeURIComponent(name)}`,
        'save pipeline',
        jsonInit('PUT', { yaml }),
      ),
    invalidate,
  })
}

export function useDeleteScopedPipeline() {
  return useApiMutation({
    meta: { errorToast: false },
    fn: ({ owner, name }: { owner: PipelineOwner; name: string }) =>
      requestJson<void>(
        `${ownerPipelinesUrl(owner)}/${encodeURIComponent(name)}`,
        'delete pipeline',
        { method: 'DELETE' },
      ),
    invalidate,
  })
}

export function useStartScopedRun() {
  return useApiMutation({
    fn: ({
      owner,
      name,
      req,
    }: {
      owner: PipelineOwner
      name: string
      req: PipelineStartRequest
    }) =>
      requestJson<PipelineRun>(
        `${ownerPipelinesUrl(owner)}/${encodeURIComponent(name)}/runs`,
        'start pipeline run',
        jsonInit('POST', req),
      ),
    invalidate,
  })
}

export type ScopedRunAction =
  | { type: 'cancel' }
  | { type: 'rerun' }
  | { type: 'approval'; id: number; decision: 'approved' | 'rejected' }

export function useScopedRunAction(owner: PipelineOwner, runId: string) {
  return useApiMutation({
    fn: (action: ScopedRunAction) => {
      const run = `${ownerRunsUrl(owner)}/${encodeURIComponent(runId)}`
      return requestJson<PipelineRun | undefined>(
        action.type === 'approval'
          ? `${run}/approvals/${action.id}`
          : `${run}/${action.type}`,
        `${action.type} pipeline run`,
        action.type === 'approval'
          ? jsonInit('POST', { decision: action.decision, comment: '' })
          : { method: 'POST' },
      )
    },
    invalidate,
  })
}

// ref: 5e164bf41696

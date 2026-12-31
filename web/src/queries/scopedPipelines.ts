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
  PipelineRun,
  PipelineSaveRequest,
  PipelineStartRequest,
} from '../types/pipelines'
import {
  isTerminalStatus,
  jsonInit,
  requestJson,
  keyedRequest,
} from './pipelines'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

export const scopedPipelineKeys = {
  all: ['scoped-pipelines'] as const,
  owner: (o: PipelineOwner) =>
    [...scopedPipelineKeys.all, ownerKey(o)] as const,
  list: (o: PipelineOwner) => [...scopedPipelineKeys.owner(o), 'list'] as const,
  runs: (o: PipelineOwner) => [...scopedPipelineKeys.owner(o), 'runs'] as const,
  run: (o: PipelineOwner, id: string) =>
    [...scopedPipelineKeys.owner(o), 'run', id] as const,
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
      queryFn: ({ signal }) =>
        requestJson<Pipeline[]>(
          ownerPipelinesUrl(owner),
          'fetch scoped pipelines',
          { signal: readSignal(signal) },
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
      retry: () => {
        for (const r of results) if (r.error) void r.refetch()
      },
    }),
  })
}

export function useScopedPipeline(owner: PipelineOwner, name: string) {
  return useQuery({
    queryKey: [...scopedPipelineKeys.owner(owner), 'one', name],
    queryFn: ({ signal }) =>
      requestJson<Pipeline>(
        `${ownerPipelinesUrl(owner)}/${encodeURIComponent(name)}`,
        'fetch pipeline',
        { signal: readSignal(signal) },
      ),
  })
}

export function useScopedRuns(owners: PipelineOwner[]) {
  return useQueries({
    queries: owners.map((owner) => ({
      queryKey: scopedPipelineKeys.runs(owner),
      queryFn: ({ signal }) =>
        requestJson<PipelineRun[]>(
          `${ownerRunsUrl(owner)}?limit=${RECENT_RUNS}`,
          'fetch scoped runs',
          { signal: readSignal(signal) },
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
    queryFn: ({ signal }) =>
      requestJson<PipelineRun>(
        `${ownerRunsUrl(owner)}/${encodeURIComponent(id)}`,
        'fetch pipeline run',
        { signal: readSignal(signal) },
      ),
    refetchInterval: (query) =>
      query.state.data && isTerminalStatus(query.state.data.status)
        ? false
        : POLL_MS,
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
      keyedRequest<PipelineRun>(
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
      const send = action.type === 'rerun' ? keyedRequest : requestJson
      return send<PipelineRun | undefined>(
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

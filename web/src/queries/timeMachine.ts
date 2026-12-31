import {
  useInfiniteQuery,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { ApiError } from '../lib/apiError'
import { envNumber } from '../lib/shellLive'
import type {
  ResourceRef,
  RestorePlan,
  RestoreResult,
  Snapshot,
  SnapshotDiff,
  SnapshotPage,
} from '../types/timeMachine'
import { useApiMutation } from './useApiMutation'

const BASE = '/api/v1/time-machine'
const PAGE_SIZE = envNumber(import.meta.env.VITE_TIME_MACHINE_PAGE_SIZE, 50)

export const timeMachineKeys = {
  all: ['time-machine'] as const,
  list: () => [...timeMachineKeys.all, 'list'] as const,
  snapshot: (id: number) => [...timeMachineKeys.all, 'snapshot', id] as const,
  previous: (id: number) => [...timeMachineKeys.all, 'previous', id] as const,
  diff: (from: number, to: number | 'now') =>
    [...timeMachineKeys.all, 'diff', from, to] as const,
  plan: (id: number, resources: ResourceRef[]) =>
    [...timeMachineKeys.all, 'plan', id, resources] as const,
}

function fetchPage(
  before: number | undefined,
  limit: number,
  signal: AbortSignal,
) {
  const q = new URLSearchParams({ limit: String(limit) })
  if (before !== undefined) q.set('before', String(before))
  return apiRequest<SnapshotPage>(`${BASE}?${q.toString()}`, {
    signal,
    fallbackMessage: 'load history failed',
  })
}

export function useSnapshotPages(enabled: boolean) {
  return useInfiniteQuery({
    queryKey: timeMachineKeys.list(),
    queryFn: ({ pageParam, signal }) => fetchPage(pageParam, PAGE_SIZE, signal),
    initialPageParam: undefined as number | undefined,
    getNextPageParam: (last) => last.next_before || undefined,
    enabled,
  })
}

export function useSnapshot(id: number) {
  return useQuery({
    queryKey: timeMachineKeys.snapshot(id),
    queryFn: ({ signal }) =>
      apiRequest<Snapshot>(`${BASE}/${id}`, {
        signal,
        fallbackMessage: 'load point failed',
      }),
  })
}

// The point just before this one, or null when it is the oldest kept.
export function usePreviousSnapshotId(id: number) {
  return useQuery({
    queryKey: timeMachineKeys.previous(id),
    queryFn: async ({ signal }) =>
      (await fetchPage(id, 1, signal)).items[0]?.id ?? null,
  })
}

export function useSnapshotDiff(from: number | null, to: number | 'now') {
  return useQuery({
    queryKey: timeMachineKeys.diff(from ?? 0, to),
    queryFn: ({ signal }) =>
      apiRequest<SnapshotDiff>(`${BASE}/${from}/diff?to=${to}`, {
        signal,
        fallbackMessage: 'compare failed',
      }),
    enabled: from !== null,
  })
}

export function useSaveSnapshot() {
  return useApiMutation<Snapshot, string, ApiError>({
    fn: (label) =>
      apiRequest<Snapshot>(BASE, {
        method: 'POST',
        body: label ? { label } : {},
        fallbackMessage: 'save failed',
      }),
    invalidate: [timeMachineKeys.all],
  })
}

export function useUpdateSnapshot() {
  return useApiMutation<
    Snapshot,
    { id: number; pinned?: boolean; label?: string },
    ApiError
  >({
    fn: ({ id, ...body }) =>
      apiRequest<Snapshot>(`${BASE}/${id}`, {
        method: 'PATCH',
        body,
        fallbackMessage: 'update failed',
      }),
    invalidate: [timeMachineKeys.all],
  })
}

export function useRestorePlan(id: number, resources: ResourceRef[]) {
  return useQuery({
    queryKey: timeMachineKeys.plan(id, resources),
    queryFn: ({ signal }) =>
      apiRequest<RestorePlan>(`${BASE}/${id}/plan`, {
        method: 'POST',
        body: { resources },
        fallbackMessage: 'plan failed',
        signal,
      }),
    // A plan is only good for the state it was made from.
    gcTime: 0,
    staleTime: Infinity,
    retry: false,
  })
}

export function useRestore(id: number) {
  const queryClient = useQueryClient()
  return useApiMutation<
    RestoreResult,
    { resources: ResourceRef[]; hash: string },
    ApiError
  >({
    invalidate: [],
    fn: async ({ resources, hash }) => {
      const { result, before_snapshot_id, undone } = await apiRequest<{
        result: RestoreResult
        before_snapshot_id?: number
        undone?: ResourceRef[]
      }>(`${BASE}/${id}/restore`, {
        method: 'POST',
        body: { resources, expected_plan_hash: hash },
        fallbackMessage: 'restore failed',
      })
      return { ...result, before_snapshot_id, undone }
    },
    // Success only: a refused hash is replanned once by the dialog itself.
    onSuccess: () => {
      void queryClient.invalidateQueries()
    },
  })
}

export function isStalePlanError(error: unknown): boolean {
  return (
    error instanceof ApiError &&
    error.status === 409 &&
    (error.code === 'plan_stale' || error.code === 'plan_hash_version')
  )
}

// ref: 75939f3ef7d9

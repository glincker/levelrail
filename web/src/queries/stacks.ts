// Fetchers and hooks for the stack endpoints (internal/api/stacks*.go).
// Experimental: only mounted behind the `iac` feature.

import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import type {
  Stack,
  StackApproveInput,
  StackApproveResult,
  StackDeleteMode,
  StackDeleteResult,
  StackDiff,
  StackDiffAgainst,
  StackHistory,
  StackList,
  StackRejectInput,
  StackRejectResult,
  StackRevisionDetail,
  StackRevisionStatus,
  StackRevisionSummary,
  StackRollbackResult,
  StackSettingsInput,
} from '../types/stacks'
import { pollMs } from '@/lib/pollTier'
import { readSignal } from '../lib/apiRequest'

export const stackKeys = {
  all: ['stacks'] as const,
  list: () => [...stackKeys.all, 'list'] as const,
  detail: (name: string) => [...stackKeys.all, 'detail', name] as const,
  history: (name: string) => [...stackKeys.all, 'history', name] as const,
  revision: (name: string, n: number) =>
    [...stackKeys.all, 'revision', name, n] as const,
  diff: (name: string, n: number, against: StackDiffAgainst) =>
    [...stackKeys.all, 'diff', name, n, against] as const,
}

const base = (name: string) => `/api/v1/stacks/${encodeURIComponent(name)}`

async function request<T>(
  url: string,
  init: RequestInit | undefined,
  what: string,
): Promise<T> {
  const res = await fetch(url, init)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${what} failed: ${String(res.status)}`),
    )
  }
  return (await res.json().catch(() => ({}))) as T
}

function json(method: string, body: unknown): RequestInit {
  return {
    method,
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  }
}

// An apply or an approval finishes elsewhere, so poll until the status settles.
export function stackRefetchMs(
  status: StackRevisionStatus | undefined,
): number | false {
  return status === 'applying' || status === 'pending_approval'
    ? pollMs('active')
    : false
}

export function stacksQueryOptions() {
  return queryOptions({
    queryKey: stackKeys.list(),
    queryFn: async ({ signal }) =>
      (
        await request<StackList>(
          '/api/v1/stacks',
          { signal: readSignal(signal) },
          'list stacks',
        )
      ).stacks,
  })
}

export function stackQueryOptions(name: string) {
  return queryOptions({
    queryKey: stackKeys.detail(name),
    queryFn: ({ signal }) =>
      request<Stack>(base(name), { signal: readSignal(signal) }, 'load stack'),
    refetchInterval: (q) => stackRefetchMs(q.state.data?.latest_status),
  })
}

export function stackHistoryQueryOptions(name: string) {
  return queryOptions({
    queryKey: stackKeys.history(name),
    queryFn: ({ signal }) =>
      request<StackHistory>(
        `${base(name)}/revisions?limit=100`,
        { signal: readSignal(signal) },
        'load revisions',
      ),
    refetchInterval: (q) =>
      stackRefetchMs(
        (q.state.data?.revisions ?? []).reduce<
          StackRevisionSummary | undefined
        >(
          (latest, r) => (latest && latest.number > r.number ? latest : r),
          undefined,
        )?.status,
      ),
  })
}

export function stackRevisionQueryOptions(name: string, n: number) {
  return queryOptions({
    queryKey: stackKeys.revision(name, n),
    queryFn: ({ signal }) =>
      request<StackRevisionDetail>(
        `${base(name)}/revisions/${String(n)}`,
        { signal: readSignal(signal) },
        'load revision',
      ),
  })
}

export function stackDiffQueryOptions(
  name: string,
  n: number,
  against: StackDiffAgainst,
) {
  return queryOptions({
    queryKey: stackKeys.diff(name, n, against),
    queryFn: ({ signal }) =>
      request<StackDiff>(
        `${base(name)}/revisions/${String(n)}/diff?against=${String(against)}`,
        { signal: readSignal(signal) },
        'load diff',
      ),
  })
}

// Null when the stack is unknown (or the feature is off), so a badge never errors a page.
export function useStackByName(name: string | undefined) {
  return useQuery({
    ...stackQueryOptions(name ?? ''),
    enabled: Boolean(name),
    retry: false,
  })
}

function useInvalidateStacks() {
  const queryClient = useQueryClient()
  return () => queryClient.invalidateQueries({ queryKey: stackKeys.all })
}

// Dry run: the server returns the plan diff for the revision and applies nothing.
export function stackRollbackPlanQueryOptions(name: string, n: number | null) {
  return queryOptions({
    queryKey: ['stack-rollback-plan', name, n] as const,
    enabled: n !== null,
    retry: false,
    gcTime: 0,
    staleTime: 0,
    queryFn: ({ signal }) =>
      request<StackDiff>(
        `${base(name)}/revisions/${String(n)}/rollback`,
        { ...json('POST', { dry_run: true }), signal },
        'preview rollback',
      ),
  })
}

export function useRollbackStack(name: string) {
  const invalidate = useInvalidateStacks()
  return useMutation({
    mutationFn: ({
      revision,
      planHash,
    }: {
      revision: number
      planHash?: string
    }) =>
      request<StackRollbackResult>(
        `${base(name)}/revisions/${String(revision)}/rollback`,
        json('POST', planHash ? { expected_plan_hash: planHash } : {}),
        'roll back',
      ),
    onSuccess: invalidate,
  })
}

export function usePinStack(name: string) {
  const invalidate = useInvalidateStacks()
  return useMutation({
    mutationFn: (revision: number | null) =>
      revision === null
        ? request<unknown>(`${base(name)}/pin`, { method: 'DELETE' }, 'unpin')
        : request<unknown>(
            `${base(name)}/pin`,
            json('PUT', { revision }),
            'pin',
          ),
    onSuccess: invalidate,
  })
}

export function useUnlockStack(name: string) {
  const invalidate = useInvalidateStacks()
  return useMutation({
    mutationFn: () =>
      request<unknown>(`${base(name)}/unlock`, { method: 'POST' }, 'unlock'),
    onSuccess: invalidate,
  })
}

// A partly failed destroy answers 502 or 423 with the per-resource lists, which the dialog shows.
async function deleteStack(
  name: string,
  mode: StackDeleteMode,
): Promise<StackDeleteResult> {
  const res = await fetch(`${base(name)}?mode=${mode}`, { method: 'DELETE' })
  if (!res.ok) {
    const body = (await res
      .clone()
      .json()
      .catch(() => null)) as StackDeleteResult | null
    if (body?.failed?.length) return body
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `delete stack failed: ${String(res.status)}`),
    )
  }
  return (await res.json().catch(() => ({}))) as StackDeleteResult
}

export function useDeleteStack(name: string) {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (mode: StackDeleteMode) => deleteStack(name, mode),
    // With databases kept the stack is gone but its result is still on screen,
    // so only the list refreshes: a detail refetch would 404 and unmount it.
    onSuccess: (res) =>
      queryClient.invalidateQueries({
        queryKey:
          res.data_kept?.length && !res.failed?.length
            ? stackKeys.list()
            : stackKeys.all,
      }),
  })
}

export function useUpdateStackSettings(name: string) {
  const invalidate = useInvalidateStacks()
  return useMutation({
    mutationFn: (input: StackSettingsInput) =>
      request<Stack>(base(name), json('PATCH', input), 'save stack settings'),
    onSuccess: invalidate,
  })
}

// Secrets go only in the request body; they are never cached or kept in state here.
export function useApproveStack(name: string) {
  const invalidate = useInvalidateStacks()
  return useMutation({
    mutationFn: ({ revision, secrets, expectedPlanHash }: StackApproveInput) =>
      request<StackApproveResult>(
        `${base(name)}/revisions/${String(revision)}/approve`,
        json('POST', {
          ...(secrets && Object.keys(secrets).length > 0 ? { secrets } : {}),
          ...(expectedPlanHash ? { expected_plan_hash: expectedPlanHash } : {}),
        }),
        'approve',
      ),
    onSuccess: invalidate,
  })
}

export function useRejectStack(name: string) {
  const invalidate = useInvalidateStacks()
  return useMutation({
    mutationFn: ({ revision, reason }: StackRejectInput) =>
      request<StackRejectResult>(
        `${base(name)}/revisions/${String(revision)}/reject`,
        json('POST', reason ? { reason } : {}),
        'reject',
      ),
    onSuccess: invalidate,
  })
}

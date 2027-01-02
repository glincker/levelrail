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
import { apiRequest } from '@/lib/apiRequest'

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
        await apiRequest<StackList>('/api/v1/stacks', {
          signal,
          fallbackMessage: 'list stacks failed',
        })
      ).stacks,
  })
}

export function stackQueryOptions(name: string) {
  return queryOptions({
    queryKey: stackKeys.detail(name),
    queryFn: ({ signal }) =>
      apiRequest<Stack>(base(name), {
        signal,
        fallbackMessage: 'load stack failed',
      }),
    refetchInterval: (q) => stackRefetchMs(q.state.data?.latest_status),
  })
}

export function stackHistoryQueryOptions(name: string) {
  return queryOptions({
    queryKey: stackKeys.history(name),
    queryFn: ({ signal }) =>
      apiRequest<StackHistory>(`${base(name)}/revisions?limit=100`, {
        signal,
        fallbackMessage: 'load revisions failed',
      }),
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
      apiRequest<StackRevisionDetail>(`${base(name)}/revisions/${String(n)}`, {
        signal,
        fallbackMessage: 'load revision failed',
      }),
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
      apiRequest<StackDiff>(
        `${base(name)}/revisions/${String(n)}/diff?against=${String(against)}`,
        { signal, fallbackMessage: 'load diff failed' },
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
      apiRequest<StackDiff>(`${base(name)}/revisions/${String(n)}/rollback`, {
        method: 'POST',
        body: { dry_run: true },
        signal,
        fallbackMessage: 'preview rollback failed',
      }),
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
      apiRequest<StackRollbackResult>(
        `${base(name)}/revisions/${String(revision)}/rollback`,
        {
          method: 'POST',
          body: planHash ? { expected_plan_hash: planHash } : {},
          fallbackMessage: 'roll back failed',
        },
      ),
    onSuccess: invalidate,
  })
}

export function usePinStack(name: string) {
  const invalidate = useInvalidateStacks()
  return useMutation({
    mutationFn: (revision: number | null) =>
      revision === null
        ? apiRequest<unknown>(`${base(name)}/pin`, {
            method: 'DELETE',
            fallbackMessage: 'unpin failed',
          })
        : apiRequest<unknown>(`${base(name)}/pin`, {
            method: 'PUT',
            body: { revision },
            fallbackMessage: 'pin failed',
          }),
    onSuccess: invalidate,
  })
}

export function useUnlockStack(name: string) {
  const invalidate = useInvalidateStacks()
  return useMutation({
    mutationFn: () =>
      apiRequest<unknown>(`${base(name)}/unlock`, {
        method: 'POST',
        fallbackMessage: 'unlock failed',
      }),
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
      apiRequest<Stack>(base(name), {
        method: 'PATCH',
        body: input,
        fallbackMessage: 'save stack settings failed',
      }),
    onSuccess: invalidate,
  })
}

// Secrets go only in the request body; they are never cached or kept in state here.
export function useApproveStack(name: string) {
  const invalidate = useInvalidateStacks()
  return useMutation({
    mutationFn: ({ revision, secrets, expectedPlanHash }: StackApproveInput) =>
      apiRequest<StackApproveResult>(
        `${base(name)}/revisions/${String(revision)}/approve`,
        {
          method: 'POST',
          body: {
            ...(secrets && Object.keys(secrets).length > 0 ? { secrets } : {}),
            ...(expectedPlanHash
              ? { expected_plan_hash: expectedPlanHash }
              : {}),
          },
          fallbackMessage: 'approve failed',
        },
      ),
    onSuccess: invalidate,
  })
}

export function useRejectStack(name: string) {
  const invalidate = useInvalidateStacks()
  return useMutation({
    mutationFn: ({ revision, reason }: StackRejectInput) =>
      apiRequest<StackRejectResult>(
        `${base(name)}/revisions/${String(revision)}/reject`,
        {
          method: 'POST',
          body: reason ? { reason } : {},
          fallbackMessage: 'reject failed',
        },
      ),
    onSuccess: invalidate,
  })
}

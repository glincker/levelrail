// Plan and apply of a new stack from rendered files: POST /api/v1/stacks/{name}/plan
// and .../apply (internal/api/stacks.go). Secret values stay out of the query cache.

import { useQuery } from '@tanstack/react-query'
import { useApiMutation } from './useApiMutation'
import { pollMs } from '@/lib/pollTier'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { stackKeys } from './stacks'
import { readSignal } from '../lib/apiRequest'

export interface StackApplyInput {
  name: string
  project: string
  files: { name: string; content: string }[]
  secrets: Record<string, string>
  // Claim existing resources that no stack owns.
  adopt?: boolean
}

export interface StackPlanPreview {
  stack_exists?: boolean
  warnings?: string[]
  // Set instead of plan when the server queued the plan as a job (202).
  poll_url?: string
  plan?: {
    hash: string
    changes:
      { kind: string; name: string; action: string; reason?: string }[] | null
  }
}

export interface StackApplyOutcome {
  pending_approval?: boolean
}

async function post<T>(
  name: string,
  verb: 'plan' | 'apply',
  body: unknown,
): Promise<T> {
  const res = await fetch(
    `/api/v1/stacks/${encodeURIComponent(name)}/${verb}`,
    {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    },
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${verb} failed: ${String(res.status)}`),
    )
  }
  return (await res.json()) as T
}

export function usePlanNewStack() {
  return useApiMutation<StackPlanPreview, StackApplyInput, ApiError>({
    gcTime: 0,
    invalidate: [],
    meta: { errorToast: false },
    fn: ({ name, ...body }) => post(name, 'plan', body),
  })
}

export interface StackPlanJob {
  status: 'queued' | 'running' | 'done' | 'failed' | 'expired'
  code?: string
  error?: string
  result?: StackPlanPreview
}

const jobUnfinished = (status: StackPlanJob['status'] | undefined) =>
  status === 'queued' || status === 'running'

async function fetchPlanJob(
  url: string,
  signal?: AbortSignal,
): Promise<StackPlanJob> {
  const res = await fetch(url, { signal: readSignal(signal) })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `plan job failed: ${String(res.status)}`),
    )
  }
  return (await res.json()) as StackPlanJob
}

// A plan with cloud kinds is a job: preview stays undefined until it is done.
export function useStackPlan() {
  const plan = usePlanNewStack()
  const pollUrl = plan.data?.plan ? undefined : plan.data?.poll_url
  const job = useQuery({
    queryKey: ['stackPlanJob', pollUrl],
    queryFn: ({ signal }) => fetchPlanJob(pollUrl ?? '', signal),
    enabled: Boolean(pollUrl),
    gcTime: 0,
    retry: false,
    refetchInterval: (query) =>
      jobUnfinished(query.state.data?.status) ? pollMs('live') : false,
  })
  const done = job.data?.status === 'done' ? job.data.result : undefined
  const preview = plan.data?.plan ? plan.data : done?.plan ? done : undefined
  const waiting =
    Boolean(pollUrl) &&
    !job.error &&
    (!job.data || jobUnfinished(job.data.status))
  return { plan, preview, job, waiting }
}

export function useApplyNewStack() {
  return useApiMutation<
    StackApplyOutcome,
    StackApplyInput & { planHash: string },
    ApiError
  >({
    gcTime: 0,
    meta: { errorToast: false },
    fn: ({ name, planHash, ...body }) =>
      post(name, 'apply', { ...body, expected_plan_hash: planHash }),
    invalidate: [stackKeys.all],
    invalidateOnError: [stackKeys.all],
  })
}

// ref: 97893132464e

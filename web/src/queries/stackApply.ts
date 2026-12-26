// Plan and apply of a new stack from rendered files: POST /api/v1/stacks/{name}/plan
// and .../apply (internal/api/stacks.go). Secret values stay out of the query cache.

import { useApiMutation } from './useApiMutation'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { stackKeys } from './stacks'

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
  // Absent when the server queued the plan as a job (202).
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

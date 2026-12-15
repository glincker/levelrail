// First-deploy checklist: GET/POST /api/v1/me/quickstart (internal/api/me_quickstart.go).

import { queryOptions, useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { useApiMutation } from './useApiMutation'
import { toast } from '@/components/ui/toast'

export type QuickstartStepId =
  'connect_source' | 'first_deploy' | 'open_app' | 'connect_hub'

export interface QuickstartStep {
  id: QuickstartStepId
  done: boolean
  skipped: boolean
  href: string
  optional: boolean
}

export interface MeQuickstart {
  steps: QuickstartStep[]
  done: number
  total: number
  next_step: string | null
  dismissed: boolean
}

export const meQuickstartKey = ['me', 'quickstart'] as const

const BASE = '/api/v1/me/quickstart'

export async function fetchMeQuickstart(): Promise<MeQuickstart> {
  const res = await fetch(BASE)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `fetch quickstart failed: ${res.status}`),
    )
  }
  return (await res.json()) as MeQuickstart
}

export function meQuickstartQueryOptions() {
  return queryOptions({
    queryKey: meQuickstartKey,
    queryFn: fetchMeQuickstart,
    staleTime: 30_000,
  })
}

/** Never throws: a 403 (ownerless token) just hides the card. */
export function useMeQuickstart() {
  return useQuery({ ...meQuickstartQueryOptions(), retry: false })
}

async function post(action: string, step?: QuickstartStepId): Promise<void> {
  const res = await fetch(`${BASE}/${action}`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: step ? JSON.stringify({ step }) : undefined,
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `quickstart ${action} failed: ${res.status}`),
    )
  }
}

export type QuickstartAction = 'skip' | 'unskip' | 'dismiss' | 'reset'

export function useQuickstartAction() {
  return useApiMutation<
    void,
    { action: QuickstartAction; step?: QuickstartStepId }
  >({
    fn: ({ action, step }) => post(action, step),
    invalidate: [meQuickstartKey],
  })
}

/** Offers a reset only once the card is dismissed or has skipped steps. */
export function useQuickstartRestore(messages: {
  done: string
  failed: string
}) {
  const { data } = useMeQuickstart()
  const act = useQuickstartAction()
  const canRestore =
    !!data && (data.dismissed || data.steps.some((s) => s.skipped))
  const restore = () => {
    act.mutate(
      { action: 'reset' },
      {
        onSuccess: () => {
          toast.add({ title: messages.done, type: 'success' })
        },
        onError: () => {
          toast.add({ title: messages.failed, type: 'error' })
        },
      },
    )
  }
  return { canRestore, restore, pending: act.isPending }
}

// ref: 420470b19844

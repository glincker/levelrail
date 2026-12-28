// Promotion history and undo for one environment (internal/api
// environment_promotions.go).

import { useInfiniteQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { appKeys } from './apps'
import { deployApprovalKeys } from './deployApprovals'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

export interface PromotionApp {
  app: string
  from_image?: string
  from_digest?: string
  to_image?: string
  to_digest?: string
  result: string
  reason?: string
}

export interface EnvironmentPromotion {
  id: string
  at: string
  by: string
  from_env?: string
  to_env: string
  apps: PromotionApp[]
  approval_id?: string
  undone_by?: string
  undo_of?: string
}

interface PromotionPage {
  items: EnvironmentPromotion[]
  next_cursor?: string
}

export interface UndoPromotionResult {
  promotion_id: string
  dry_run: boolean
  needs_approval: boolean
  batch_id?: string
  apps: PromotionApp[]
  restored: number
  pending: number
}

export const promotionKeys = {
  list: (envId: string) => ['environments', 'promotions', envId] as const,
}

const PAGE = 10

async function send<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(path, init)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `request failed: ${res.status}`),
    )
  }
  return (await res.json()) as T
}

export function useEnvironmentPromotions(envId: string) {
  return useInfiniteQuery({
    queryKey: promotionKeys.list(envId),
    initialPageParam: '',
    queryFn: ({ signal, pageParam }) => {
      const qs = new URLSearchParams({ limit: String(PAGE) })
      if (pageParam !== '') qs.set('cursor', pageParam)
      return send<PromotionPage>(
        `/api/v1/environments/${encodeURIComponent(envId)}/promotions?${qs.toString()}`,
        { signal: readSignal(signal) },
      )
    },
    getNextPageParam: (last) => last.next_cursor || undefined,
  })
}

interface UndoInput {
  promotionId: string
  dryRun: boolean
}

// A dry run changes nothing, so it invalidates nothing beyond the list.
export function useUndoPromotion(envId: string) {
  const queryClient = useQueryClient()
  return useApiMutation({
    meta: { errorToast: false },
    // A refused undo (409) means the list behind the dialog is stale.
    onError: (_err, vars: UndoInput) => {
      if (!vars.dryRun) {
        void queryClient.invalidateQueries({
          queryKey: promotionKeys.list(envId),
        })
      }
    },
    fn: ({ promotionId, dryRun }: UndoInput) =>
      send<UndoPromotionResult>(
        `/api/v1/environments/${encodeURIComponent(envId)}/promotions/${encodeURIComponent(promotionId)}/undo`,
        {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          // Confirm is implied by the dialog showing the plan first.
          body: JSON.stringify(dryRun ? { dry_run: true } : { confirm: true }),
        },
      ),
    invalidate: (vars) =>
      vars.dryRun
        ? []
        : [promotionKeys.list(envId), appKeys.list(), deployApprovalKeys.all],
  })
}

// ref: e77079b14bea

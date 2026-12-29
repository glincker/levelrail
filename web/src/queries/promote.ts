// Query-key factory, fetchers, and mutation hook for
// GET /api/v1/apps/{name}/promote/preview and POST
// /api/v1/apps/{name}/promote (internal/api/promote.go). Kept in its own
// module, the same "genuinely different resource" reasoning
// queries/deployCompare.ts's own doc comment already gives for deploys.ts.

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { pollMs } from '@/lib/pollTier'
import type {
  AutoPromoteResource,
  PromotePreviewResource,
} from '../types/promote'
import type { DeployApprovalResource } from '../types/deployApproval'
import { appKeys } from './apps'
import { deployKeys } from './deploys'
import { deployAttemptKeys } from './deployAttempts'
import { deployApprovalKeys } from './deployApprovals'
import { scheduledDeployKeys, type ScheduledDeploy } from './scheduledDeploys'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { apiRequest, readSignal } from '../lib/apiRequest'
import { randomId } from '../lib/randomId'

export const promoteKeys = {
  all: ['promote'] as const,
  preview: (appName: string, to: string, target: string) =>
    [...promoteKeys.all, 'preview', appName, to, target] as const,
}

export async function fetchPromotePreview(
  appName: string,
  to: string,
  target: string,
  signal?: AbortSignal,
): Promise<PromotePreviewResource> {
  const params = new URLSearchParams({ to })
  if (target) {
    params.set('target', target)
  }
  return apiRequest<PromotePreviewResource>(
    `/api/v1/apps/${encodeURIComponent(appName)}/promote/preview?${params.toString()}`,
    { fallbackMessage: 'preview promotion failed', signal },
  )
}

// Not a suspense query: this feeds PromoteAppDialog's own preview panel,
// which only exists once an environment is picked inside an already-open
// dialog, the same "enabled once a prerequisite is chosen" shape
// useEnvironmentListOptional already has for its own dialog.
export function usePromotePreview(appName: string, to: string, target: string) {
  return useQuery({
    queryKey: promoteKeys.preview(appName, to, target),
    queryFn: ({ signal }) => fetchPromotePreview(appName, to, target, signal),
    enabled: to !== '',
    retry: false,
  })
}

// Bulk project promote (queries/environmentPromote.ts) request and plan shapes.
export type PromoteAppStatus = string

export interface PromoteAppPlan {
  source_app: string
  target_app: string
  from_image: string
  to_image: string
  status: PromoteAppStatus
  reason?: string
  sbom_url?: string
  warnings?: string[]
  scheduled_deploy_id?: string
}

export interface PromoteEnvDiff {
  key: string
  status: string
}

export interface PromotePreview {
  apps: PromoteAppPlan[]
  env_diff: PromoteEnvDiff[]
  // How many apps would change.
  changed: number
  needs_approval: boolean
  needs_confirmation: boolean
}

export interface PromoteRequest {
  from: string
  to: string
  confirm: boolean
  include_env: boolean
  force: boolean
  // RFC 3339; schedules the promotions instead of running them.
  run_at?: string
}

export interface PromoteResult {
  batch_id: string
  apps: PromoteAppPlan[]
  promoted: number
  pending: number
  scheduled?: number
}

interface PromoteAppInput {
  to: string
  target: string
  // confirm must be true to promote into a protected environment
  // (internal/api's environmentNeedsConfirmation); derived from
  // PromoteAppDialog's own ProtectedEnvironmentNotice acknowledgment.
  confirm?: boolean
  includeEnv?: boolean
  force?: boolean
  overrideSoak?: boolean
  overrideFreeze?: boolean
  overrideReason?: string
  // RFC 3339; schedules the promotion, which takes no override.
  runAt?: string
}

// PromoteAppResult mirrors triggerDeploy's own TriggerDeployResult
// (queries/deploys.ts): a flat { name, image } on the wire for the
// common case, or pending_approval instead when the destination
// environment is protected and this was accepted as a pending approval
// rather than applied, or scheduled when runAt was sent.
export type PromoteAppResult =
  | { name: string; image: string }
  | { pending_approval: DeployApprovalResource }
  | { scheduled: ScheduledDeploy }

export function isPendingPromoteApproval(
  result: PromoteAppResult,
): result is { pending_approval: DeployApprovalResource } {
  return (
    typeof result === 'object' &&
    result !== null &&
    'pending_approval' in result &&
    result.pending_approval != null
  )
}

export function isScheduledPromotion(
  result: PromoteAppResult,
): result is { scheduled: ScheduledDeploy } {
  return 'scheduled' in result && result.scheduled != null
}

export async function promoteApp(
  appName: string,
  input: PromoteAppInput,
): Promise<PromoteAppResult> {
  const res = await fetch(
    `/api/v1/apps/${encodeURIComponent(appName)}/promote`,
    {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
        ...(input.runAt ? { 'Idempotency-Key': randomId() } : {}),
      },
      body: JSON.stringify({
        to: input.to,
        target: input.target || undefined,
        confirm: input.confirm ?? false,
        include_env: input.includeEnv || undefined,
        force: input.force || undefined,
        override_soak: input.overrideSoak || undefined,
        override_freeze: input.overrideFreeze || undefined,
        override_reason: input.overrideFreeze
          ? input.overrideReason
          : undefined,
        run_at: input.runAt,
      }),
    },
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `promote app failed: ${res.status}`),
    )
  }
  return (await res.json()) as PromoteAppResult
}

// The mutated app is the *target*, not appName itself (promote.go moves
// appName's image onto a sibling app), so invalidation targets whatever
// name the response actually reports, the same "trust the response, not
// the caller's own name" shape useSetAppEnvironment already has for its
// own updated.name. When the result is a pending approval instead
// (isPendingPromoteApproval), nothing promoted yet, so only the
// approvals queue is invalidated.
export function usePromoteApp(appName: string) {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: (input: PromoteAppInput) => promoteApp(appName, input),
    onSuccess: (result) => {
      if (isPendingPromoteApproval(result)) {
        void queryClient.invalidateQueries({
          queryKey: deployApprovalKeys.all,
        })
        return
      }
      if (isScheduledPromotion(result)) {
        void queryClient.invalidateQueries({
          queryKey: scheduledDeployKeys.list(result.scheduled.service_name),
        })
        return
      }
      void queryClient.invalidateQueries({
        queryKey: appKeys.detail(result.name),
      })
      void queryClient.invalidateQueries({ queryKey: appKeys.list() })
      void queryClient.invalidateQueries({
        queryKey: deployKeys.status(result.name),
      })
      void queryClient.invalidateQueries({
        queryKey: deployAttemptKeys.list(result.name),
      })
    },
  })
}

export const autoPromoteKey = (appName: string) =>
  [...promoteKeys.all, 'auto', appName] as const

async function autoPromoteRequest(
  appName: string,
  init?: RequestInit,
): Promise<AutoPromoteResource> {
  const res = await fetch(
    `/api/v1/apps/${encodeURIComponent(appName)}/auto-promote`,
    init,
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `auto-promote failed: ${res.status}`),
    )
  }
  return (await res.json()) as AutoPromoteResource
}

export function useAutoPromote(appName: string, enabled: boolean) {
  return useQuery({
    queryKey: autoPromoteKey(appName),
    queryFn: ({ signal }) =>
      autoPromoteRequest(appName, { signal: readSignal(signal) }),
    enabled,
    retry: false,
    // Only a switched-on app has a soak that moves.
    refetchInterval: (q) => (q.state.data?.enabled ? pollMs('active') : false),
  })
}

export function useSetAutoPromote(appName: string) {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: (input: { enabled: boolean; target: string }) =>
      autoPromoteRequest(appName, {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          enabled: input.enabled,
          target: input.target || undefined,
        }),
      }),
    onSuccess: (result) => {
      queryClient.setQueryData(autoPromoteKey(appName), result)
    },
  })
}

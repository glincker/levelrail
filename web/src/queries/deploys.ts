// Query-key factory and fetchers for the deploy sub-resource of an app:
// GET/POST /api/v1/apps/{name}/deploys (internal/api/deploys.go). Kept
// in its own module rather than folded into queries/apps.ts because it
// is genuinely a different resource with a different shape (a condition
// list, not an AppDetail), even though it nests under the same app name.
//
// Important framing carried over from internal/api/deploys.go's own doc
// comment: GET here returns the app's *current* reconcile conditions,
// not a deploy history log. internal/store.UpsertConditions only ever
// persists the latest condition per (controller, condition type) pair.
// Nothing in this module should be named or shaped to imply an
// attempt-by-attempt log exists yet.

import { useTranslation } from 'react-i18next'
import { toast } from '@/components/ui/toast'
import {
  queryOptions,
  useMutation,
  useQueryClient,
  useSuspenseQuery,
} from '@tanstack/react-query'
import type { QueryClient } from '@tanstack/react-query'
import type { AppDetail } from '../types/appDetail'
import type { ReconcileCondition } from '../types/deploy'
import type { DeployApprovalResource } from '../types/deployApproval'
import type { NodeWait } from '../types/deployAttempt'
import { appKeys } from './apps'
import { deployAttemptKeys } from './deployAttempts'
import { deployApprovalKeys } from './deployApprovals'
import { apiRequest } from '../lib/apiRequest'

export const deployKeys = {
  status: (appName: string) => [...appKeys.detail(appName), 'deploys'] as const,
}

export async function fetchDeployStatus(
  appName: string,
  signal?: AbortSignal,
): Promise<ReconcileCondition[]> {
  const body = await apiRequest<ReconcileCondition[] | null>(
    `/api/v1/apps/${encodeURIComponent(appName)}/deploys`,
    { fallbackMessage: 'fetch deploy status failed', signal },
  )
  return body ?? []
}

export function deployStatusQueryOptions(appName: string) {
  return queryOptions({
    queryKey: deployKeys.status(appName),
    queryFn: ({ signal }) => fetchDeployStatus(appName, signal),
  })
}

export function useDeployStatus(appName: string) {
  return useSuspenseQuery(deployStatusQueryOptions(appName))
}

// POST /api/v1/apps/{name}/deploys (internal/api/apps.go's
// handleTriggerDeploy). Per that handler's own doc comment, this only
// points desired_services.image at a new tag; nothing here builds an
// image, streams progress, or watches the resulting reconcile complete.
// There is no backend SSE endpoint yet for a live build/deploy log, so
// this deliberately stays a fire-and-forget trigger, not a connection
// this hook keeps open.
//
// confirm must be true to deploy into an app tagged with a protected
// environment (internal/api's environmentNeedsConfirmation); callers
// derive it from ProtectedEnvironmentNotice's own acknowledgment
// checkbox, gated on useProtectedEnvironment (queries/environments.ts).
export interface TriggerDeployInput {
  image: string
  confirm?: boolean
  /** Re-resolve the tag and fail instead of deploying a cached image. */
  pull?: boolean
  overrideFreeze?: boolean
  overrideReason?: string
  /** Overrides a blocking deploy policy; the server requires root and records the reason. */
  overridePolicyReason?: string
  /** The violation codes the person saw and accepts; the server refuses if another one blocks. */
  overridePolicyCodes?: string[]
  /** The deploy attempt this retries, recorded for rerun lineage. */
  rerunOf?: string
  /** Let the deploy wait when the app's server is offline instead of refusing it. */
  queueWhileOffline?: boolean
  /** Says why, kept as the deploy's note. */
  message?: string
}

// TriggerDeployResult mirrors internal/api's deployTriggerResult
// (deploys.go): the common case is a flat AppDetail on the wire
// (unchanged from before this type existed); pendingApproval is only
// ever set instead, when the target environment is protected and the
// deploy was accepted as a pending approval rather than applied. Only
// one of the two is ever meaningfully populated; callers branch on
// pending_approval's presence first.
export type TriggerDeployResult = DeployWarningFields &
  (
    | (AppDetail & { waiting_for_node?: NodeWait })
    | { pending_approval: DeployApprovalResource }
  )

// The deploy went ahead, but the server has something to say about it.
export interface DeployWarningFields {
  warning?: string
  cdn_warning?: string
}

export function deployWarnings(
  result: TriggerDeployResult,
): ['imageUnverified' | 'cdnNotPurged', string][] {
  const found: ['imageUnverified' | 'cdnNotPurged', string][] = []
  if (result.warning) found.push(['imageUnverified', result.warning])
  if (result.cdn_warning) found.push(['cdnNotPurged', result.cdn_warning])
  return found
}

/** The offline server the deploy waits for; undefined when it was applied. */
export function nodeWaitOf(result: TriggerDeployResult): NodeWait | undefined {
  return isPendingApproval(result) ? undefined : result.waiting_for_node
}

export function isPendingApproval(
  result: TriggerDeployResult,
): result is { pending_approval: DeployApprovalResource } {
  return (
    typeof result === 'object' &&
    result !== null &&
    'pending_approval' in result &&
    result.pending_approval != null
  )
}

export async function triggerDeploy(
  appName: string,
  input: TriggerDeployInput,
): Promise<TriggerDeployResult> {
  return apiRequest<TriggerDeployResult>(
    `/api/v1/apps/${encodeURIComponent(appName)}/deploys`,
    {
      method: 'POST',
      body: {
        image: input.image,
        confirm: input.confirm ?? false,
        pull: input.pull ?? false,
        override_freeze: input.overrideFreeze ?? false,
        override_reason: input.overrideReason ?? '',
        ...(input.overridePolicyReason
          ? {
              override_policy: true,
              override_policy_reason: input.overridePolicyReason,
              override_policy_codes: input.overridePolicyCodes ?? [],
            }
          : {}),
        ...(input.rerunOf ? { rerun_of: input.rerunOf } : {}),
        ...(input.message ? { message: input.message } : {}),
        ...(input.queueWhileOffline ? { queue_while_offline: true } : {}),
      },
      fallbackMessage: 'trigger deploy failed',
    },
  )
}

// On success, updates both the app detail cache (the response is the
// updated AppDetail with its new image) and invalidates the deploy
// status query, since triggering a deploy changes what the next
// reconcile reports. Also invalidates the real deploy-attempts history
// list (queries/deployAttempts.ts): internal/api/deploys.go's
// handleTriggerDeploy now saves a real deploy_attempts row on every
// call (see that handler's own doc comment on why the plain image-tag
// path gets one too), so a caller watching DeployAttemptsList (the
// Deploys section, or DeployAttemptsList.tsx's own rollback button
// reusing this exact mutation) needs its history to refresh the moment
// a trigger succeeds, not on the next unrelated navigation.
//
// When the result is a pending approval instead (isPendingApproval),
// none of that applies yet: nothing deployed, so only the approvals
// queue itself is invalidated, letting the app detail page's own
// pending-approval banner (PendingDeployApprovalBanner.tsx) pick it up.
export function applyTriggerDeployResult(
  queryClient: QueryClient,
  appName: string,
  result: TriggerDeployResult,
) {
  if (isPendingApproval(result)) {
    void queryClient.invalidateQueries({ queryKey: deployApprovalKeys.all })
    return
  }
  queryClient.setQueryData(appKeys.detail(appName), result)
  void queryClient.invalidateQueries({ queryKey: deployKeys.status(appName) })
  void queryClient.invalidateQueries({
    queryKey: deployAttemptKeys.list(appName),
  })
}

export function useTriggerDeploy(appName: string) {
  const queryClient = useQueryClient()
  const { t } = useTranslation('appRows')
  return useMutation({
    mutationFn: (input: TriggerDeployInput) => triggerDeploy(appName, input),
    onSuccess: (result, input) => {
      applyTriggerDeployResult(queryClient, appName, result)
      for (const [key, description] of deployWarnings(result)) {
        // With a message sent, `warning` may be about the message, not the image.
        const title =
          key === 'imageUnverified' && input.message ? 'deployWarning' : key
        toast.add({ title: t(title), description, type: 'warning' })
      }
    },
  })
}

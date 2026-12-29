// Query-key factory and fetchers for GET/POST
// /api/v1/apps/{name}/deploy-notify-targets and DELETE
// .../deploy-notify-targets/{id} (internal/api/deploy_notify_targets.go,
// wave-2 roadmap item #5). Kept in its own module for the same reason
// queries/alerts.ts is: a genuinely different resource shape than
// AppDetail, nested under the same app name, and distinct from
// queries/alerts.ts itself since deploy-outcome notify targets and
// alert rules are two separate backend concepts (see
// internal/alerting/deploy_notify.go's own doc comment) even though
// their CRUD shape looks similar.

import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import type {
  CreateDeployNotifyTargetRequest,
  DeployNotifyTarget,
} from '../types/deployNotify'
import { appKeys } from './apps'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { apiRequest, readSignal } from '../lib/apiRequest'

export const deployNotifyTargetKeys = {
  all: (appName: string) =>
    [...appKeys.detail(appName), 'deploy-notify-targets'] as const,
  list: (appName: string) =>
    [...deployNotifyTargetKeys.all(appName), 'list'] as const,
}

// GET /api/v1/apps/{name}/deploy-notify-targets. Returns every target
// scoped to this app, enabled and disabled
// (handleListDeployNotifyTargets's own doc comment), so this fetcher
// does no client-side filtering either.
export async function fetchDeployNotifyTargets(
  appName: string,
  signal?: AbortSignal,
): Promise<DeployNotifyTarget[]> {
  const res = await fetch(
    `/api/v1/apps/${encodeURIComponent(appName)}/deploy-notify-targets`,
    { signal: readSignal(signal) },
  )
  if (res.status === 501) {
    throw new ApiError(
      501,
      'deploy notifications are not configured on this control plane',
    )
  }
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(
        res,
        `fetch deploy notify targets failed: ${res.status}`,
      ),
    )
  }
  return ((await res.json()) as DeployNotifyTarget[] | null) ?? []
}

export function deployNotifyTargetListQueryOptions(appName: string) {
  return queryOptions({
    queryKey: deployNotifyTargetKeys.list(appName),
    queryFn: ({ signal }) => fetchDeployNotifyTargets(appName, signal),
  })
}

export function useDeployNotifyTargets(appName: string) {
  return useQuery(deployNotifyTargetListQueryOptions(appName))
}

// POST /api/v1/apps/{name}/deploy-notify-targets
// (handleCreateDeployNotifyTarget). Returns the full server-assigned
// target (id, resource_id), invalidated back into the list query on
// success rather than optimistically appended, the same reasoning
// queries/alerts.ts's own createAlertRule doc comment gives.
export async function createDeployNotifyTarget(
  appName: string,
  req: CreateDeployNotifyTargetRequest,
): Promise<DeployNotifyTarget> {
  return apiRequest<DeployNotifyTarget>(
    `/api/v1/apps/${encodeURIComponent(appName)}/deploy-notify-targets`,
    {
      method: 'POST',
      body: req,
      fallbackMessage: 'create deploy notify target failed',
    },
  )
}

export function useCreateDeployNotifyTarget(appName: string) {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: (req: CreateDeployNotifyTargetRequest) =>
      createDeployNotifyTarget(appName, req),
    onSuccess: () => {
      void queryClient.invalidateQueries({
        queryKey: deployNotifyTargetKeys.list(appName),
      })
    },
  })
}

// DELETE /api/v1/apps/{name}/deploy-notify-targets/{id}
// (handleDeleteDeployNotifyTarget). 204 on success, no body to parse.
export async function deleteDeployNotifyTarget(
  appName: string,
  id: string,
): Promise<void> {
  const res = await fetch(
    `/api/v1/apps/${encodeURIComponent(appName)}/deploy-notify-targets/${encodeURIComponent(id)}`,
    { method: 'DELETE' },
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(
        res,
        `delete deploy notify target failed: ${res.status}`,
      ),
    )
  }
}

export function useDeleteDeployNotifyTarget(appName: string) {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: (id: string) => deleteDeployNotifyTarget(appName, id),
    onSuccess: () => {
      void queryClient.invalidateQueries({
        queryKey: deployNotifyTargetKeys.list(appName),
      })
    },
  })
}

export interface ApplyFailure {
  app: string
  message: string
}

// One app at a time; an app that already has the channel is left alone.
export async function addNotifyTargetToApps(
  apps: string[],
  req: CreateDeployNotifyTargetRequest,
): Promise<ApplyFailure[]> {
  const failed: ApplyFailure[] = []
  for (const app of apps) {
    try {
      const existing = await fetchDeployNotifyTargets(app)
      if (existing.some((x) => x.channel_id === req.channel_id)) continue
      await createDeployNotifyTarget(app, req)
    } catch (err) {
      failed.push({
        app,
        message: err instanceof Error ? err.message : String(err),
      })
    }
  }
  return failed
}

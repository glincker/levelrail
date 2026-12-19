// Bulk promote between two environments of a project, plus approval of the
// batch a protected target creates (internal/api environment promote and
// deploy-approvals batches handlers).

import { queryOptions } from '@tanstack/react-query'
import { appKeys } from './apps'
import { deployApprovalKeys } from './deployApprovals'
import { EnvApiError } from './envProtection'
import { useApiMutation } from './useApiMutation'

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
}

export interface PromoteEnvDiff {
  key: string
  status: string
}

export interface PromotePreview {
  apps: PromoteAppPlan[]
  env_diff: PromoteEnvDiff[]
  changed: boolean
  needs_approval: boolean
  needs_confirmation: boolean
}

export interface PromoteRequest {
  from: string
  to: string
  confirm: boolean
  include_env: boolean
  force: boolean
}

export interface PromoteResult {
  batch_id: string
  apps: PromoteAppPlan[]
  promoted: number
  pending: number
}

export const promoteKeys = {
  preview: (projectId: string, from: string, to: string) =>
    ['environments', 'promote-preview', projectId, from, to] as const,
}

async function send<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(path, init)
  if (!res.ok) {
    // EnvApiError carries the refusal code so the step-up gate can match it.
    const body = (await res.json().catch(() => null)) as {
      error?: string
      code?: string
    } | null
    throw new EnvApiError(
      res.status,
      body?.error ?? `request failed: ${String(res.status)}`,
      body?.code ?? '',
    )
  }
  return (await res.json()) as T
}

export function promotePreviewQueryOptions(
  projectId: string,
  from: string,
  to: string,
  open: boolean,
) {
  const params = new URLSearchParams({ from, to })
  return queryOptions({
    queryKey: promoteKeys.preview(projectId, from, to),
    queryFn: () =>
      send<PromotePreview>(
        `/api/v1/projects/${encodeURIComponent(projectId)}/environments/promote-preview?${params.toString()}`,
      ),
    // Only fetched once the confirm dialog is open, never on page load.
    enabled: open && projectId !== '' && from !== '' && to !== '',
    staleTime: 0,
    gcTime: 0,
  })
}

export function usePromoteEnvironment(projectId: string) {
  return useApiMutation({
    meta: { errorToast: false },
    fn: (body: PromoteRequest) =>
      send<PromoteResult>(
        `/api/v1/projects/${encodeURIComponent(projectId)}/environments/promote`,
        {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(body),
        },
      ),
    invalidate: [appKeys.list(), deployApprovalKeys.all],
  })
}

export function useApproveBatch() {
  return useApiMutation({
    meta: { errorToast: false },
    fn: (batch: string) =>
      send<unknown>(
        `/api/v1/deploy-approvals/batches/${encodeURIComponent(batch)}/approve`,
        { method: 'POST' },
      ),
    invalidate: [appKeys.list(), deployApprovalKeys.all],
  })
}

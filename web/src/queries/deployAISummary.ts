// GET and POST /api/v1/deploys/{id}/ai-summary (internal/api/deploy_ai_summary.go):
// the AI written cause and next step of a failed deploy, off until the runtime setting is on.

import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { postJson } from './deployControl'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

export interface DeployAISummaryText {
  deploy_id: string
  app_name: string
  status: 'ready' | 'failed'
  cause?: string
  next_step?: string
  provider?: string
  model?: string
  error?: string
  created_at: string
}

export interface DeployAISummary {
  deploy_id: string
  enabled: boolean
  configured: boolean
  failed: boolean
  state: string
  summary: DeployAISummaryText | null
}

export const deployAISummaryKeys = {
  one: (deployId: string) => ['deploy-ai-summary', deployId] as const,
}

function summaryUrl(deployId: string): string {
  return `/api/v1/deploys/${encodeURIComponent(deployId)}/ai-summary`
}

/** Null when the control plane has no summarizer (501) or the deploy is gone (404). */
async function fetchDeployAISummary(
  deployId: string,
  signal?: AbortSignal,
): Promise<DeployAISummary | null> {
  const res = await fetch(summaryUrl(deployId), { signal: readSignal(signal) })
  if (res.status === 404 || res.status === 501) return null
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `deploy ai summary failed: ${res.status}`),
    )
  }
  return (await res.json()) as DeployAISummary
}

export function useDeployAISummary(deployId: string, enabled: boolean) {
  return useQuery({
    queryKey: deployAISummaryKeys.one(deployId),
    queryFn: ({ signal }) => fetchDeployAISummary(deployId, signal),
    enabled,
    staleTime: 30_000,
  })
}

export function useGenerateDeployAISummary(deployId: string) {
  const queryClient = useQueryClient()
  return useApiMutation<DeployAISummary>({
    fn: () =>
      postJson<DeployAISummary>(summaryUrl(deployId), {}, 'deploy ai summary'),
    invalidate: [],
    onSuccess: (data) => {
      queryClient.setQueryData(deployAISummaryKeys.one(deployId), data)
    },
  })
}

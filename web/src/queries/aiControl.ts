import {
  queryOptions,
  useMutation,
  useQueryClient,
  useSuspenseQuery,
} from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { tokenKeys } from './tokens'

export const aiControlKeys = {
  all: ['ai-control'] as const,
}

export type AiControlMode = 'off' | 'observe' | 'operate' | 'admin'

// Matches internal/api's aiControlResource.
export interface AiControlSettings {
  mode: AiControlMode
  allowed_env_kinds: string[]
  env_kinds: string[]
  admin_available: boolean
  agent_token_count: number
  updated_at: string
  updated_by: string
}

export interface UpdateAiControlRequest {
  mode: AiControlMode
  allowed_env_kinds: string[]
}

export async function fetchAiControl(
  signal?: AbortSignal,
): Promise<AiControlSettings> {
  return apiRequest<AiControlSettings>('/api/v1/settings/ai-control', {
    fallbackMessage: 'fetch AI control failed',
    signal,
  })
}

export function aiControlQueryOptions() {
  return queryOptions({
    queryKey: aiControlKeys.all,
    queryFn: ({ signal }) => fetchAiControl(signal),
    staleTime: 10_000,
  })
}

export function useAiControl() {
  return useSuspenseQuery(aiControlQueryOptions())
}

export async function updateAiControl(
  req: UpdateAiControlRequest,
): Promise<AiControlSettings> {
  return apiRequest<AiControlSettings>('/api/v1/settings/ai-control', {
    method: 'PUT',
    body: req,
    fallbackMessage: 'update AI control failed',
  })
}

export function useUpdateAiControl() {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: updateAiControl,
    onSuccess: (data) => {
      queryClient.setQueryData(aiControlKeys.all, data)
    },
  })
}

export async function revokeAgentTokens(): Promise<{ revoked: number }> {
  return apiRequest<{ revoked: number }>(
    '/api/v1/settings/ai-control/revoke-agent-tokens',
    { method: 'POST', fallbackMessage: 'revoke agent tokens failed' },
  )
}

export function useRevokeAgentTokens() {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: revokeAgentTokens,
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: aiControlKeys.all })
      void queryClient.invalidateQueries({ queryKey: tokenKeys.list() })
    },
  })
}

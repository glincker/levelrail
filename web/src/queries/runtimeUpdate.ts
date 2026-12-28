import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

// Matches internal/api's runtimeUpdateResource.
export interface RuntimeUpdate {
  supported: boolean
  reason?: string
  packages: { name: string; current_version?: string; new_version: string }[]
  checks: { name: string; status: 'ok' | 'warn' | 'block'; message: string }[]
  blocked: boolean
  fingerprint?: string
}

const path = (nodeId: string) =>
  `/api/v1/nodes/${encodeURIComponent(nodeId)}/runtime-update`

export function useRuntimeUpdate(nodeId: string, enabled: boolean) {
  return useQuery({
    queryKey: ['runtime-update', nodeId],
    queryFn: ({ signal }) =>
      apiRequest<RuntimeUpdate>(path(nodeId), {
        signal,
        fallbackMessage: 'preview runtime update failed',
      }),
    enabled,
    retry: false,
    gcTime: 0,
  })
}

export function useStartRuntimeUpdate(nodeId: string) {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (fingerprint: string) =>
      apiRequest(path(nodeId), {
        method: 'POST',
        body: { confirm: 'docker', fingerprint },
        fallbackMessage: 'start runtime update failed',
      }),
    onSuccess: () => queryClient.invalidateQueries(),
  })
}

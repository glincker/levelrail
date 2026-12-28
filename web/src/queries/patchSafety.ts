import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

// Matches internal/api's patchSafetyResource.
export interface PatchSafety {
  enabled: boolean
  databases: { name: string; skipped?: string; missing_target?: boolean }[]
}

const path = (nodeId: string) =>
  `/api/v1/nodes/${encodeURIComponent(nodeId)}/patch-safety`

export function usePatchSafety(nodeId: string) {
  return useQuery({
    queryKey: ['patch-safety', nodeId],
    queryFn: ({ signal }) =>
      apiRequest<PatchSafety>(path(nodeId), {
        signal,
        fallbackMessage: 'fetch patch safety failed',
      }),
    retry: false,
  })
}

export function useSetPatchSafety(nodeId: string) {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (enabled: boolean) =>
      apiRequest<PatchSafety>(path(nodeId), {
        method: 'PUT',
        body: { enabled },
        fallbackMessage: 'save patch safety failed',
      }),
    onSuccess: (data) =>
      queryClient.setQueryData(['patch-safety', nodeId], data),
  })
}

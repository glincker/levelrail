import { useQuery } from '@tanstack/react-query'
import { ApiError } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'

export interface BuildRecord {
  id: string
  claims: {
    digest?: string
    builder_node_id?: string
    builder_trust?: string
    source_ref?: string
  }
  signature: string
  key_id: string
  created_at: string
}

// GET /api/v1/builds/{id}/record: null when there is no record (404) or no support (501).
export function useBuildRecord(deployId: string, enabled: boolean) {
  return useQuery<BuildRecord | null, Error>({
    queryKey: ['build-record', deployId] as const,
    queryFn: async ({ signal }) => {
      try {
        return await apiRequest<BuildRecord>(
          `/api/v1/builds/${encodeURIComponent(deployId)}/record`,
          { signal, fallbackMessage: 'fetch build record failed' },
        )
      } catch (error) {
        if (
          error instanceof ApiError &&
          (error.status === 404 || error.status === 501)
        ) {
          return null
        }
        throw error
      }
    },
    enabled,
    retry: false,
    staleTime: 60_000,
  })
}

// ref: 8fbb685a0cc3

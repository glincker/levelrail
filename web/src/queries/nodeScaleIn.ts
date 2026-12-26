// GET /api/v1/nodes/scale-in/preview (internal/api/node_scale_in.go): read only.
import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { pollMs } from '../lib/pollTier'

export interface ScaleInCandidate {
  node_id: string
  node_name: string
  pool: string
  idle_minutes: number
  monthly_price?: number
}

export interface ScaleInPreview {
  enabled: boolean
  dry_run_only: boolean
  idle_minutes: number
  candidates: ScaleInCandidate[] | null
  monthly_saving: number
  unpriced_candidates: number
}

export function useNodeScaleInPreview() {
  return useQuery({
    queryKey: ['nodes', 'scale-in-preview'] as const,
    queryFn: async ({ signal }) => {
      const res = await fetch('/api/v1/nodes/scale-in/preview', { signal })
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(
            res,
            `scale-in preview failed: ${String(res.status)}`,
          ),
        )
      }
      return (await res.json()) as ScaleInPreview
    },
    refetchInterval: pollMs('steady'),
    retry: false,
  })
}

// ref: f26a391643a2

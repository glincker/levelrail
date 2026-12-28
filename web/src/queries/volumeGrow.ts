// POST /api/v1/apps/{name}/volumes/{volume}/growth-check (internal/api/volume_grow.go): a disk check, nothing is changed.
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

export type VolumeGrowCheck = {
  app: string
  volume: string
  node_id?: string
  target_bytes: number
  used_bytes?: number
  node_free_bytes?: number
  growth_bytes: number
  can_grow: boolean
  applied: boolean
  reason?: string
  note: string
  transfer_pointer: string
}

type Vars = { size: string }

export function useVolumeGrowCheck(app: string, volume: string) {
  return useApiMutation<VolumeGrowCheck, Vars>({
    fn: async ({ size }) => {
      return apiRequest<VolumeGrowCheck>(
        `/api/v1/apps/${encodeURIComponent(app)}/volumes/${encodeURIComponent(volume)}/growth-check`,
        {
          method: 'POST',
          body: { size, dry_run: true },
          fallbackMessage: 'volume grow check failed',
        },
      )
    },
    invalidate: [],
  })
}

// ref: 5d3b60fe4751

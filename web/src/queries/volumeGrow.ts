// POST /api/v1/apps/{name}/volumes/{volume}/growth-check (internal/api/volume_grow.go): a disk check, nothing is changed.
import { ApiError, readErrorMessage } from '../lib/apiError'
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
      const res = await fetch(
        `/api/v1/apps/${encodeURIComponent(app)}/volumes/${encodeURIComponent(volume)}/growth-check`,
        {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ size, dry_run: true }),
        },
      )
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(
            res,
            `volume grow check failed: ${res.status}`,
          ),
        )
      }
      return (await res.json()) as VolumeGrowCheck
    },
    invalidate: [],
  })
}

// ref: 5d3b60fe4751

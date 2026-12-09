// GET /api/v1/apps/{name}/volumes/{volume}/size-history (internal/api/apps_resource.go).
import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'

export const SIZE_RANGES = { '24h': 1, '7d': 7, '30d': 30 } as const

export type SizeRange = keyof typeof SIZE_RANGES

const DAY_MS = 86_400_000

export interface VolumeSizePoint {
  at: string
  used_bytes: number
}

export interface VolumeSizeWindow {
  points: VolumeSizePoint[]
  from: Date
  to: Date
}

export function useVolumeSizeHistory(
  app: string,
  volume: string,
  range: SizeRange,
) {
  return useQuery({
    queryKey: ['apps', app, 'volumes', volume, 'size-history', range],
    queryFn: async (): Promise<VolumeSizeWindow> => {
      const to = new Date()
      const from = new Date(to.getTime() - SIZE_RANGES[range] * DAY_MS)
      const q = new URLSearchParams({
        from: from.toISOString(),
        to: to.toISOString(),
      })
      const res = await fetch(
        `/api/v1/apps/${encodeURIComponent(app)}/volumes/${encodeURIComponent(volume)}/size-history?${q.toString()}`,
      )
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `size history failed: ${res.status}`),
        )
      }
      return { points: (await res.json()) as VolumeSizePoint[], from, to }
    },
  })
}

// ref: be8c5f927463

// GET /api/v1/health-presets (handleGetHealthPresets): the one preset list the CLI shares.
import { queryOptions, useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

export interface HealthPreset {
  id: string
  path: string
  hint: string
}

export interface HealthPresetTiming {
  interval_seconds: number
  timeout_seconds: number
  failures: number
}

export interface HealthPresetCatalog {
  presets: HealthPreset[]
  readiness: HealthPresetTiming
  liveness: HealthPresetTiming
}

export function healthPresetsQueryOptions() {
  return queryOptions({
    queryKey: ['health-presets'] as const,
    queryFn: async ({ signal }): Promise<HealthPresetCatalog> => {
      return apiRequest<HealthPresetCatalog>('/api/v1/health-presets', {
        fallbackMessage: 'load health presets failed',
        signal,
      })
    },
    staleTime: Infinity,
  })
}

/** Empty until the catalog loads; the custom path field always works without it. */
export function useHealthPresets(): HealthPresetCatalog | undefined {
  return useQuery({ ...healthPresetsQueryOptions(), retry: false }).data
}

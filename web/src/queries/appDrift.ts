// GET /api/v1/apps/{name}/drift. Disabled by default so it never adds a
// request to a page's first load; callers enable it with an explicit action.

import { queryOptions } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'

export interface AppDriftChange {
  field: string
  from: string
  to: string
}

export interface AppDriftEnvChange {
  key: string
  status: string
}

export interface AppDrift {
  drifted: boolean
  baseline_deploy_id?: string
  changes: AppDriftChange[]
  env_changes: AppDriftEnvChange[]
}

export function appDriftQueryOptions(name: string, enabled: boolean) {
  return queryOptions({
    queryKey: ['apps', name, 'drift'] as const,
    queryFn: async (): Promise<AppDrift> => {
      const res = await fetch(`/api/v1/apps/${encodeURIComponent(name)}/drift`)
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `fetch drift failed: ${res.status}`),
        )
      }
      return (await res.json()) as AppDrift
    },
    enabled: enabled && name !== '',
  })
}

// GET /api/v1/secrets/stale (internal/api/secrets_stale.go), root only. Names and ages, never values.
import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { readSignal } from '../lib/apiRequest'

export interface StaleSecret {
  scope: 'app' | 'project' | 'organization' | 'environment'
  owner: string
  key: string
  updated_at: string
  age_days: number
}

export interface StaleSecretsResponse {
  max_age_days: number
  total: number
  items: StaleSecret[] | null
}

export function useStaleSecrets(enabled: boolean) {
  return useQuery({
    // Under 'secrets' so replacing a value refreshes the list.
    queryKey: ['secrets', 'stale'],
    enabled,
    retry: false,
    queryFn: async ({ signal }): Promise<StaleSecretsResponse> => {
      const res = await fetch('/api/v1/secrets/stale', {
        signal: readSignal(signal),
      })
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(
            res,
            `Loading old secrets failed: ${String(res.status)}`,
          ),
        )
      }
      return (await res.json()) as StaleSecretsResponse
    },
  })
}

// ref: 77af2089c0fe

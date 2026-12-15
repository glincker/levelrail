import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { secretKeys } from './secrets'
import { useApiMutation } from './useApiMutation'

// Matches expiringSecretResource in internal/api/secret_expiry.go.
export interface ExpiringSecret {
  app: string
  key: string
  expires_at: string
  days_left: number
  expired: boolean
}

export interface ExpiringSecretsResponse {
  warn_days: number
  items: ExpiringSecret[]
}

export const secretExpiryKeys = {
  expiring: (days?: number) =>
    ['secrets', 'expiring', days ?? 'default'] as const,
}

async function fail(res: Response, what: string): Promise<never> {
  throw new ApiError(
    res.status,
    await readErrorMessage(res, `${what} failed: ${String(res.status)}`),
  )
}

export interface SetSecretExpiryVars {
  key: string
  // YYYY-MM-DD, or an empty string to clear.
  expiresAt: string
}

export function useSetSecretExpiry(app: string) {
  return useApiMutation<void, SetSecretExpiryVars>({
    meta: { errorToast: false },
    invalidate: [secretKeys.list(app), ['secrets', 'expiring']],
    fn: async ({ key, expiresAt }) => {
      const res = await fetch(
        `/api/v1/apps/${encodeURIComponent(app)}/secrets/${encodeURIComponent(key)}/expiry`,
        {
          method: 'PUT',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ expires_at: expiresAt }),
        },
      )
      if (!res.ok) return fail(res, 'set secret expiry')
    },
  })
}

/** Root only: other callers get 403, so pass enabled=false for them. */
export function useExpiringSecrets(enabled: boolean, days?: number) {
  return useQuery({
    queryKey: secretExpiryKeys.expiring(days),
    enabled,
    retry: false,
    queryFn: async ({ signal }): Promise<ExpiringSecretsResponse> => {
      const qs = days === undefined ? '' : `?days=${String(days)}`
      const res = await fetch(`/api/v1/secrets/expiring${qs}`, { signal })
      if (!res.ok) return fail(res, 'fetch expiring secrets')
      return (await res.json()) as ExpiringSecretsResponse
    },
  })
}

// ref: 5df0fe5e2c08

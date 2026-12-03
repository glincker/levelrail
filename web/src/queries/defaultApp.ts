// GET/PUT/DELETE /api/v1/settings/ingress/default-app (internal/api/ingress_default_app.go).
import { queryOptions, useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { runtimeSettingsKeys } from './runtimeSettings'
import { useApiMutation } from './useApiMutation'

const URL = '/api/v1/settings/ingress/default-app'
const POLL_MS = Number(import.meta.env.VITE_DEFAULT_APP_POLL_MS ?? 5000)

export const DEFAULT_APP_NOT_APPLIED = 'default_app_not_applied'

export interface DefaultApp {
  app: string
  source: string
  routed: boolean
  verified: boolean
  reason: string
  plain_http: boolean
  urls: string[]
  notes: string[]
}

export const defaultAppKeys = { all: ['ingress-default-app'] as const }

async function read(res: Response, what: string): Promise<DefaultApp> {
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${what} failed: ${res.status}`),
    )
  }
  return (await res.json()) as DefaultApp
}

export function defaultAppQueryOptions() {
  return queryOptions({
    queryKey: defaultAppKeys.all,
    queryFn: async () => read(await fetch(URL), 'fetch default app'),
    staleTime: 10_000,
    retry: false,
  })
}

export function useDefaultApp() {
  return useQuery({
    ...defaultAppQueryOptions(),
    // An unverified answer settles on a later ingress pass.
    refetchInterval: (q) =>
      q.state.data && !q.state.data.verified ? POLL_MS : false,
  })
}

/** A name sets the default app, null turns it off. */
export function useSwitchDefaultApp() {
  const queryClient = useQueryClient()
  const touched = [defaultAppKeys.all, runtimeSettingsKeys.all]
  return useApiMutation<DefaultApp, string | null>({
    meta: { errorToast: false },
    fn: async (app) =>
      read(
        await fetch(
          URL,
          app === null
            ? { method: 'DELETE' }
            : {
                method: 'PUT',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({ app, confirm_weakening: true }),
              },
        ),
        'save default app',
      ),
    invalidate: touched,
    // A refused change restores the previous value on the server, so reread.
    onError: () => {
      for (const queryKey of touched) {
        void queryClient.invalidateQueries({ queryKey })
      }
    },
  })
}
// ref: 42a84255dfb1

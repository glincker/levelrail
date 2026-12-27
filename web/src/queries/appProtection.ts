import { useQuery, useQueryClient } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

// Matches internal/api's appProtectionResource.
export interface AppProtectionState {
  protected: boolean
  protection?: { reason: string; created_by?: string; created_at?: string }
}

export const appProtectionKey = (app: string) =>
  ['app-protection', app] as const

const path = (app: string) =>
  `/api/v1/apps/${encodeURIComponent(app)}/protection`

export function useAppProtection(app: string) {
  return useQuery({
    queryKey: appProtectionKey(app),
    queryFn: ({ signal }) =>
      apiRequest<AppProtectionState>(path(app), {
        signal,
        fallbackMessage: 'fetch app protection failed',
      }),
  })
}

// A null reason unlocks the app.
export function useSetAppProtection(app: string) {
  const qc = useQueryClient()
  return useApiMutation({
    meta: { errorToast: false },
    fn: (reason: string | null) =>
      apiRequest<AppProtectionState>(path(app), {
        method: reason === null ? 'DELETE' : 'PUT',
        body: reason === null ? undefined : { reason },
        fallbackMessage: 'change app protection failed',
      }),
    invalidate: [],
    onSuccess: (data) => {
      qc.setQueryData(appProtectionKey(app), data)
    },
  })
}

// ref: 63f145143d8f

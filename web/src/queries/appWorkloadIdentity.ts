import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

export interface TrustSnippet {
  provider: 'aws' | 'gcp' | 'azure' | 'vault'
  title: string
  body: string
}

// Matches internal/api's workloadIdentityResource; the token itself is never returned.
export interface AppWorkloadIdentity {
  app: string
  enabled: boolean
  audiences: string[]
  ttl_seconds: number
  configured: boolean
  issuer_url?: string
  jwks_url?: string
  subject: string
  mount_path?: string
  trust: TrustSnippet[]
}

export interface AppWorkloadIdentityPatch {
  enabled?: boolean
  audiences?: string[]
}

const key = (app: string) => ['app-workload-identity', app] as const
const path = (app: string) => `/api/v1/apps/${encodeURIComponent(app)}/identity`

export function useAppWorkloadIdentity(app: string) {
  return useQuery({
    queryKey: key(app),
    queryFn: ({ signal }) =>
      apiRequest<AppWorkloadIdentity>(path(app), {
        signal,
        fallbackMessage: 'fetch workload identity failed',
      }),
  })
}

export function useSetAppWorkloadIdentity(app: string) {
  return useApiMutation({
    fn: (patch: AppWorkloadIdentityPatch) =>
      apiRequest<AppWorkloadIdentity>(path(app), {
        method: 'PUT',
        body: patch,
        fallbackMessage: 'set workload identity failed',
      }),
    invalidate: [key(app)],
  })
}

// ref: 8309ef4d80b9

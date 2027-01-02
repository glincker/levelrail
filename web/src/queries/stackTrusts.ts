import { queryOptions } from '@tanstack/react-query'
import { useApiMutation } from './useApiMutation'
import { ApiError } from '../lib/apiError'
import type { CIProvider } from '../lib/ciProviders'
import { apiRequest } from '@/lib/apiRequest'

export interface StackTrust {
  id: string
  provider: CIProvider
  issuer?: string
  protected_ref_only?: boolean
  warning?: string
  repository: string
  ref_pattern: string
  environment: string
  subject_pattern: string
  verbs: string[]
  created_by: string
  created_at: string
}

export interface StackTrustInput {
  provider: CIProvider
  issuer?: string
  org_id?: string
  repository: string
  ref_pattern: string
  environment: string
  subject_pattern?: string
  verbs: string[]
}

const base = (name: string) =>
  `/api/v1/stacks/${encodeURIComponent(name)}/oidc-trusts`

export const stackTrustKeys = {
  list: (name: string) => ['stacks', 'oidc-trusts', name] as const,
}

export function stackTrustsQueryOptions(name: string) {
  return queryOptions({
    queryKey: stackTrustKeys.list(name),
    queryFn: async ({ signal }) => {
      const body = await apiRequest<{ trusts?: StackTrust[] | null }>(
        base(name),
        { signal, fallbackMessage: 'list stack trusts failed' },
      )
      return body.trusts ?? []
    },
  })
}

export function useAddStackTrust(name: string) {
  return useApiMutation<StackTrust, StackTrustInput, ApiError>({
    meta: { errorToast: false },
    fn: async (input) => {
      return apiRequest<StackTrust>(base(name), {
        method: 'POST',
        body: input,
        fallbackMessage: 'add stack trust failed',
      })
    },
    invalidate: [stackTrustKeys.list(name)],
  })
}

export function useRemoveStackTrust(name: string) {
  return useApiMutation<void, string, ApiError>({
    meta: { errorToast: false },
    fn: async (id) => {
      await apiRequest(`${base(name)}/${encodeURIComponent(id)}`, {
        method: 'DELETE',
        fallbackMessage: 'remove stack trust failed',
      })
    },
    invalidate: [stackTrustKeys.list(name)],
  })
}

// ref: 081906a79718

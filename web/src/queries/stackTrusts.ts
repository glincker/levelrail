import { queryOptions } from '@tanstack/react-query'
import { useApiMutation } from './useApiMutation'
import { ApiError, readErrorMessage } from '../lib/apiError'
import type { CIProvider } from '../lib/ciProviders'
import { readSignal } from '../lib/apiRequest'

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

async function send(
  url: string,
  init: RequestInit | undefined,
  what: string,
): Promise<Response> {
  const res = await fetch(url, init)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${what} failed: ${String(res.status)}`),
    )
  }
  return res
}

export function stackTrustsQueryOptions(name: string) {
  return queryOptions({
    queryKey: stackTrustKeys.list(name),
    queryFn: async ({ signal }) => {
      const res = await send(
        base(name),
        { signal: readSignal(signal) },
        'list stack trusts',
      )
      const body = (await res.json()) as { trusts?: StackTrust[] | null }
      return body.trusts ?? []
    },
  })
}

export function useAddStackTrust(name: string) {
  return useApiMutation<StackTrust, StackTrustInput, ApiError>({
    meta: { errorToast: false },
    fn: async (input) => {
      const res = await send(
        base(name),
        {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(input),
        },
        'add stack trust',
      )
      return (await res.json()) as StackTrust
    },
    invalidate: [stackTrustKeys.list(name)],
  })
}

export function useRemoveStackTrust(name: string) {
  return useApiMutation<void, string, ApiError>({
    meta: { errorToast: false },
    fn: async (id) => {
      await send(
        `${base(name)}/${encodeURIComponent(id)}`,
        { method: 'DELETE' },
        'remove stack trust',
      )
    },
    invalidate: [stackTrustKeys.list(name)],
  })
}

// ref: 081906a79718

import { useApiMutation } from './useApiMutation'
import { apiRequest } from '../lib/apiRequest'

export interface OraclePolicyKitInput {
  group_name: string
  compartment: string
  manage: boolean
}

export interface OraclePolicyKitResult {
  policy_name: string
  statements: string[] | null
  policy_text: string
  oci_cli: string
  notes: string[] | null
}

// Returns text only; the server creates nothing at Oracle.
export function useOraclePolicyKit() {
  return useApiMutation({
    meta: { errorToast: false },
    invalidate: [],
    fn: (body: OraclePolicyKitInput) =>
      apiRequest<OraclePolicyKitResult>(
        '/api/v1/cloud-accounts/oracle/policy-kit',
        { method: 'POST', body, fallbackMessage: 'policy kit failed' },
      ),
  })
}

// ref: 7b8bac073375

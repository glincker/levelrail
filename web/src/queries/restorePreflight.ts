import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

export interface RestorePreflightInput {
  setup_token: string
  endpoint: string
  region: string
  bucket: string
  prefix: string
  access_key_id: string
  secret_access_key: string
  path_style: boolean
  identity: string
}

export interface RestorePreflightSnapshot {
  key: string
  install_id: string
  created_at: string
  age_seconds: number
  size_bytes: number
  schema: 'compatible' | 'newer' | 'unknown'
}

export interface RestorePreflightResult {
  total: number
  snapshots: RestorePreflightSnapshot[]
  key_check: 'opens' | 'wrong_key' | 'unreadable' | 'not_checked'
  truncated: boolean
  command?: string
}

async function restorePreflight(
  input: RestorePreflightInput,
): Promise<RestorePreflightResult> {
  return apiRequest<RestorePreflightResult>('/api/v1/setup/restore-preflight', {
    method: 'POST',
    body: input,
    fallbackMessage: 'restore preflight failed',
  })
}

export function useRestorePreflight() {
  return useApiMutation({ fn: restorePreflight, invalidate: [] })
}

// ref: 79ef99ee91f4

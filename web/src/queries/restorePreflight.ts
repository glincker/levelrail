import { readErrorMessage } from '../lib/apiError'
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
  const res = await fetch('/api/v1/setup/restore-preflight', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(input),
  })
  if (!res.ok) {
    throw new Error(
      await readErrorMessage(res, `restore preflight failed: ${res.status}`),
    )
  }
  return (await res.json()) as RestorePreflightResult
}

export function useRestorePreflight() {
  return useApiMutation({ fn: restorePreflight, invalidate: [] })
}

// ref: 79ef99ee91f4

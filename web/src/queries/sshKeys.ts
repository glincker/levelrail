// GET/POST/DELETE /api/v1/settings/ssh-keys (internal/api/account_ssh_keys.go). Public half only.

import { queryOptions, useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

export interface SshKey {
  id: string
  name: string
  public_key: string
  key_type: string
  fingerprint: string
  created_at: string
}

export const sshKeysKey = ['ssh-keys'] as const

const ENDPOINT = '/api/v1/settings/ssh-keys'

async function check(res: Response, what: string): Promise<void> {
  if (res.ok) return
  throw new ApiError(
    res.status,
    await readErrorMessage(res, `${what} failed: ${res.status}`),
  )
}

export function sshKeysQueryOptions() {
  return queryOptions({
    queryKey: sshKeysKey,
    queryFn: async ({ signal }): Promise<SshKey[]> => {
      const res = await fetch(ENDPOINT, { signal: readSignal(signal) })
      await check(res, 'list ssh keys')
      return (await res.json()) as SshKey[]
    },
    staleTime: 30_000,
  })
}

export function useSshKeys() {
  return useQuery(sshKeysQueryOptions())
}

export function useAddSshKey() {
  return useApiMutation<SshKey, { name: string; public_key: string }>({
    meta: { errorToast: false },
    fn: async (body) => {
      const res = await fetch(ENDPOINT, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(body),
      })
      await check(res, 'add ssh key')
      return (await res.json()) as SshKey
    },
    invalidate: [sshKeysKey],
  })
}

export function useDeleteSshKey() {
  return useApiMutation<void, string>({
    meta: { errorToast: false },
    fn: async (id) => {
      const res = await fetch(`${ENDPOINT}/${encodeURIComponent(id)}`, {
        method: 'DELETE',
      })
      await check(res, 'delete ssh key')
    },
    invalidate: [sshKeysKey],
  })
}

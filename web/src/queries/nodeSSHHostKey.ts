// Host key status and accept for SSH provisioned nodes (internal/api/node_ssh_host_key.go).

import { useQuery } from '@tanstack/react-query'
import { EnvApiError, type StepUpScope } from './envProtection'
import { useApiMutation } from './useApiMutation'
import { nodeKeys } from './nodes'
import { pollMs } from '@/lib/pollTier'
import { readSignal } from '../lib/apiRequest'

export interface NodeSSHHostKey {
  node_id?: string
  pinned: string
  pending?: string
  pending_type?: string
  pending_seen_at?: string
  mismatch: boolean
}

export const SSH_HOST_KEY_STEP_UP: StepUpScope = {
  action: 'manage',
  app: 'ssh-host-key-accept',
}

const hostKeyKey = (id: string) =>
  [...nodeKeys.detail(id), 'ssh-host-key'] as const

export async function parseError(res: Response): Promise<never> {
  const body = (await res.json().catch(() => null)) as {
    error?: string
    code?: string
  } | null
  throw new EnvApiError(
    res.status,
    body?.error ?? `request failed: ${String(res.status)}`,
    body?.code ?? '',
  )
}

export function useNodeSSHHostKey(id: string, enabled: boolean) {
  return useQuery({
    queryKey: hostKeyKey(id),
    enabled,
    refetchInterval: pollMs('active'),
    retry: false,
    queryFn: async ({ signal }) => {
      const res = await fetch(
        `/api/v1/nodes/${encodeURIComponent(id)}/ssh-host-key`,
        { signal: readSignal(signal) },
      )
      if (res.status === 404) return null
      if (!res.ok) return parseError(res)
      return (await res.json()) as NodeSSHHostKey
    },
  })
}

export function useAcceptNodeSSHHostKey(id: string) {
  return useApiMutation<NodeSSHHostKey, string>({
    meta: { errorToast: false },
    invalidate: [hostKeyKey(id), nodeKeys.list(), nodeKeys.detail(id)],
    fn: async (fingerprint) => {
      const res = await fetch(
        `/api/v1/nodes/${encodeURIComponent(id)}/ssh-host-key/accept`,
        {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ fingerprint }),
        },
      )
      if (!res.ok) return parseError(res)
      return (await res.json()) as NodeSSHHostKey
    },
  })
}

// ref: 366393e33f0c

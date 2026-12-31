import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  isTerminalSSHProvisionStatus,
  type SSHNodeProvisionResource,
  type SSHProvisionPreflightResource,
} from '../types/nodeSSHProvision'
import { apiRequest, readSignal } from '../lib/apiRequest'
import { parseError, type NodeSSHHostKey } from './nodeSSHHostKey'
import { useApiMutation } from './useApiMutation'

export const sshNodeProvisionKeys = {
  all: ['ssh-node-provisions'] as const,
  list: () => [...sshNodeProvisionKeys.all, 'list'] as const,
  detail: (id: string) => [...sshNodeProvisionKeys.all, 'detail', id] as const,
  hostKey: (id: string) =>
    [...sshNodeProvisionKeys.all, 'host-key', id] as const,
}

// CreateSSHNodeProvisionInput mirrors internal/api's
// createSSHNodeProvisionRequest. auth is one of two credential shapes;
// neither is ever stored past the one provisioning call this starts.
export interface CreateSSHNodeProvisionInput {
  host: string
  port?: number
  username: string
  auth:
    | { type: 'key'; private_key: string; passphrase?: string }
    | { type: 'password'; password: string }
  name: string
  role: 'general' | 'build'
  control_plane_addr: string
  host_key_fingerprint?: string
  insecure_skip_host_key_check?: boolean
}

export interface SSHProvisionPreflightInput {
  host: string
  port?: number
}

async function preflightSSHNodeProvision(
  input: SSHProvisionPreflightInput,
): Promise<SSHProvisionPreflightResource> {
  return apiRequest<SSHProvisionPreflightResource>(
    '/api/v1/nodes/ssh-provision/preflight',
    {
      method: 'POST',
      body: input,
      fallbackMessage: 'read the server host key failed',
    },
  )
}

// Reads the server's host keys without authenticating; nothing is cached.
export function usePreflightSSHNodeProvision() {
  return useMutation({
    meta: { errorToast: false },
    mutationFn: preflightSSHNodeProvision,
  })
}

async function createSSHNodeProvision(
  input: CreateSSHNodeProvisionInput,
): Promise<SSHNodeProvisionResource> {
  return apiRequest<SSHNodeProvisionResource>('/api/v1/nodes/ssh-provision', {
    method: 'POST',
    body: input,
    fallbackMessage: 'create ssh node provision failed',
  })
}

export function useCreateSSHNodeProvision() {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: createSSHNodeProvision,
    onSuccess: () => {
      void queryClient.invalidateQueries({
        queryKey: sshNodeProvisionKeys.all,
      })
    },
  })
}

async function fetchSSHNodeProvision(
  id: string,
  signal?: AbortSignal,
): Promise<SSHNodeProvisionResource> {
  return apiRequest<SSHNodeProvisionResource>(
    `/api/v1/ssh-node-provisions/${encodeURIComponent(id)}`,
    { fallbackMessage: 'fetch ssh node provision failed', signal },
  )
}

// SSH_PROVISION_POLL_INTERVAL_MS is shorter than node-provision's own
// PROVISION_POLL_INTERVAL_MS (nodeProvision.ts): there is no third-party
// provider API to be polite to here, and the operator is watching a live
// install log they'd like to feel responsive.
const SSH_PROVISION_POLL_INTERVAL_MS = 2_000

// Callers watch the returned status themselves (see AddNodeWizardSSH)
// and invalidate the node list once it turns "ready": refetchInterval
// must stay a pure function of query state, not a place to run side
// effects, the same rule useNodeProvision's own doc comment gives.
export function useSSHNodeProvision(id: string | null) {
  return useQuery({
    queryKey: sshNodeProvisionKeys.detail(id ?? ''),
    queryFn: ({ signal }) => fetchSSHNodeProvision(id ?? '', signal),
    enabled: id !== null,
    refetchInterval: (query) => {
      const status = query.state.data?.status
      return status === 'ready' || status === 'failed'
        ? false
        : SSH_PROVISION_POLL_INTERVAL_MS
    },
  })
}

async function fetchSSHNodeProvisions(
  signal?: AbortSignal,
): Promise<SSHNodeProvisionResource[]> {
  const body = await apiRequest<SSHNodeProvisionResource[] | null>(
    '/api/v1/ssh-node-provisions',
    { fallbackMessage: 'fetch ssh node provisions failed', signal },
  )
  return Array.isArray(body) ? body : []
}

// Polls only while an install is still running.
export function useSSHNodeProvisions() {
  return useQuery({
    queryKey: sshNodeProvisionKeys.list(),
    queryFn: ({ signal }) => fetchSSHNodeProvisions(signal),
    retry: false,
    refetchInterval: (query) =>
      query.state.data?.some((p) => !isTerminalSSHProvisionStatus(p.status))
        ? SSH_PROVISION_POLL_INTERVAL_MS
        : false,
  })
}

// Rows come newest first: only the newest per name counts, and not once a server has that name.
export function visibleSSHInstalls(
  rows: SSHNodeProvisionResource[],
  nodeNames: ReadonlySet<string>,
): SSHNodeProvisionResource[] {
  const seen = new Set<string>()
  return rows.filter((row) => {
    if (seen.has(row.name)) return false
    seen.add(row.name)
    if (row.status === 'ready') return false
    return !(row.status === 'failed' && nodeNames.has(row.name))
  })
}

const hostKeyUrl = (id: string) =>
  `/api/v1/ssh-node-provisions/${encodeURIComponent(id)}/host-key`

export function useSSHProvisionHostKey(id: string) {
  return useQuery({
    queryKey: sshNodeProvisionKeys.hostKey(id),
    retry: false,
    queryFn: async ({ signal }) => {
      const res = await fetch(hostKeyUrl(id), { signal: readSignal(signal) })
      if (res.status === 404) return null
      if (!res.ok) return parseError(res)
      return (await res.json()) as NodeSSHHostKey
    },
  })
}

export function useAcceptSSHProvisionHostKey(id: string) {
  return useApiMutation<NodeSSHHostKey, string>({
    meta: { errorToast: false },
    invalidate: [sshNodeProvisionKeys.hostKey(id)],
    fn: async (fingerprint) => {
      const res = await fetch(`${hostKeyUrl(id)}/accept`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ fingerprint }),
      })
      if (!res.ok) return parseError(res)
      return (await res.json()) as NodeSSHHostKey
    },
  })
}

import { useQuery } from '@tanstack/react-query'
import type { SSHGuard } from '../types/sshGuard'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { pollMs } from '../lib/pollTier'
import { useApiMutation } from './useApiMutation'

export const sshGuardKeys = {
  node: (id: string) => ['ssh-guard', id] as const,
}

function path(id: string, tail = ''): string {
  return `/api/v1/nodes/${encodeURIComponent(id)}/ssh-guard${tail}`
}

async function parse(res: Response, what: string): Promise<SSHGuard> {
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${what} failed: ${String(res.status)}`),
    )
  }
  return (await res.json()) as SSHGuard
}

export function useSSHGuard(nodeId: string) {
  return useQuery({
    queryKey: sshGuardKeys.node(nodeId),
    retry: false,
    refetchInterval: pollMs('steady'),
    queryFn: async ({ signal }) =>
      parse(await fetch(path(nodeId), { signal }), 'load SSH guard'),
  })
}

export type SSHGuardChange =
  | { kind: 'enable'; enabled: boolean }
  | { kind: 'unblock'; ip: string }
  | { kind: 'unblockAll' }
  | { kind: 'allow'; cidr: string }
  | { kind: 'disallow'; cidr: string }

function request(change: SSHGuardChange): [string, string, object] {
  switch (change.kind) {
    case 'enable':
      return ['PUT', '', { enabled: change.enabled }]
    case 'unblock':
      return ['POST', '/unblock', { ip: change.ip }]
    case 'unblockAll':
      return ['POST', '/unblock', { all: true }]
    case 'allow':
      return ['POST', '/allow', { cidr: change.cidr }]
    case 'disallow':
      return ['DELETE', '/allow', { cidr: change.cidr }]
  }
}

export function useChangeSSHGuard(nodeId: string) {
  return useApiMutation({
    meta: { errorToast: false },
    fn: async (change: SSHGuardChange) => {
      const [method, tail, body] = request(change)
      return parse(
        await fetch(path(nodeId, tail), {
          method,
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(body),
        }),
        'change SSH guard',
      )
    },
    invalidate: [sshGuardKeys.node(nodeId)],
  })
}

// ref: 52d30d0df87a

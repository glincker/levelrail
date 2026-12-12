import { queryOptions, useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { backupTargetKeys } from './backupTargets'
import { useApiMutation } from './useApiMutation'

export interface PeerBackupCode {
  code: string
  expires_at: string
}

export interface PeerBackupClient {
  id: string
  name: string
  created_at: string
}

const clientsKey = ['peer-backups', 'clients'] as const

export function usePeerBackupClients(enabled: boolean) {
  return useQuery({
    ...queryOptions({
      queryKey: clientsKey,
      queryFn: ({ signal }) =>
        apiRequest<PeerBackupClient[]>('/api/v1/peer-backups/clients', {
          signal,
          fallbackMessage: 'Failed to list paired servers',
        }),
    }),
    enabled,
    retry: false,
  })
}

export function useCreatePeerBackupCode() {
  return useApiMutation<PeerBackupCode, string>({
    fn: (url) =>
      apiRequest<PeerBackupCode>('/api/v1/peer-backups/codes', {
        method: 'POST',
        body: { url },
        fallbackMessage: 'Failed to create a pairing code',
      }),
    invalidate: [],
  })
}

export function useRevokePeerBackupClient() {
  return useApiMutation<null, { id: string; deleteFiles: boolean }>({
    fn: ({ id, deleteFiles }) =>
      apiRequest<null>(
        `/api/v1/peer-backups/clients/${encodeURIComponent(id)}${deleteFiles ? '?delete_files=true' : ''}`,
        { method: 'DELETE', fallbackMessage: 'Failed to revoke the server' },
      ),
    invalidate: [clientsKey],
  })
}

export function usePairPeerBackupTarget() {
  return useApiMutation<{ id: string }, { name: string; code: string }>({
    fn: (body) =>
      apiRequest<{ id: string }>('/api/v1/backup-targets/pair-peer', {
        method: 'POST',
        body,
        fallbackMessage: 'Failed to pair with the other server',
      }),
    invalidate: [backupTargetKeys.all],
  })
}

// ref: eb3d4afd0d2a

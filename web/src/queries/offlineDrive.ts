// The removable backup drive (internal/api/offline_drive.go).
import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

export interface OfflineDriveStatus {
  path: string
  present: boolean
  approved: boolean
  problem?: string
  mount_source?: string
  last_seen?: string
  inventory?: { copies: number; bytes: number; newest_backup?: string }
}

const KEY = ['offline-drive'] as const
const BASE = '/api/v1/backups/offline-drive'
const options = { fallbackMessage: 'backup drive' }

export function useOfflineDrive() {
  return useQuery({
    queryKey: KEY,
    queryFn: ({ signal }) =>
      apiRequest<OfflineDriveStatus>(BASE, { ...options, signal }),
    // Only an admin may read it; do not retry a refusal.
    retry: false,
  })
}

export function useOfflineDriveAction(action: 'approve' | 'sync') {
  return useApiMutation({
    fn: () => apiRequest(`${BASE}/${action}`, { ...options, method: 'POST' }),
    invalidate: [KEY],
  })
}

// ref: ba5d94385f43

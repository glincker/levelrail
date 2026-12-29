// What losing one server costs (GET /api/v1/nodes/failure-simulation).

import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

export type ServerLossStatus =
  | 'proven'
  | 'stale'
  | 'failing'
  | 'never'
  | 'local_only'
  | 'no_backup'
  | 'unknown'

export interface ServerLossItem {
  kind: 'volume' | 'database' | 'host_path'
  app?: string
  name: string
  status: ServerLossStatus
  backup_age_seconds?: number
  last_proven_at?: string
}

export interface ServerLossReport {
  control_plane_lost: boolean
  placed: Array<{
    name: string
    node_id?: string
    node_name?: string
    unplaced?: string
  }>
  data: {
    items: ServerLossItem[]
    proven: number
    unproven: number
    no_backup: number
    unknown: number
    oldest_proven_backup_age_seconds?: number
  }
}

export function useServerLoss(nodeId: string) {
  return useQuery({
    queryKey: ['placement', 'server-loss', nodeId] as const,
    queryFn: ({ signal }) =>
      apiRequest<ServerLossReport>(
        `/api/v1/nodes/failure-simulation?node=${encodeURIComponent(nodeId)}`,
        { fallbackMessage: 'server loss report failed', signal },
      ),
    retry: false,
  })
}

// ref: 4a17437f0be1

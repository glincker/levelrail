import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

/** Everything a delete can also remove outside the app. DNS is a parameter of its own on the server. */
export type CleanupKind = 'webhook' | 'dns' | 'alerts' | 'status' | 'monitors'

/** What a project delete offers; its DNS records keep their own rules. */
export const PROJECT_CLEANUP_KINDS: readonly CleanupKind[] = [
  'webhook',
  'alerts',
  'status',
  'monitors',
]

export type RemovalReason =
  | 'no_access'
  | 'added_by_hand'
  | 'owner_unknown'
  | 'not_recorded'
  | 'unsupported'
  | 'shared'
  | 'on_status_page'
  | 'in_use'
  | 'unconfirmed'
  | 'unreadable'
  | 'failed'
  | 'dns_failed'
  | 'dns_changed'

export interface RemovalItem {
  id?: string
  name: string
  detail?: string
  removable: boolean
  reason?: RemovalReason
  message?: string
}

export interface RemovalGroup {
  kind: CleanupKind
  allowed: boolean
  items: RemovalItem[]
  after_undo?: boolean
  reason?: RemovalReason
}

export interface RemovalReference {
  app: string
  kind: 'start_order' | 'link' | 'variable'
  detail?: string
}

// Matches internal/api's appRemovalPlan.
export interface AppRemovalPlan {
  groups: RemovalGroup[]
  used_by: RemovalReference[]
  used_by_hidden: number
  used_by_incomplete?: boolean
}

// Matches internal/api's removalResult.
export interface RemovalResult {
  app: string
  kind: CleanupKind
  id?: string
  name?: string
  detail?: string
  // scheduled: a DNS record that goes when the undo window ends.
  state: 'removed' | 'scheduled' | 'kept' | 'unclear'
  reason?: RemovalReason
  message?: string
}

export function useAppRemovalPlan(app: string, enabled: boolean) {
  return useQuery({
    queryKey: ['app-removal-plan', app] as const,
    enabled,
    // Always read again: another app may have started using this one since.
    staleTime: 0,
    retry: false,
    queryFn: async ({ signal }): Promise<AppRemovalPlan> => {
      const raw = await apiRequest<Partial<AppRemovalPlan> | null>(
        `/api/v1/apps/${encodeURIComponent(app)}/removal-plan`,
        { signal, fallbackMessage: 'fetch removal plan failed' },
      )
      return {
        groups: raw?.groups ?? [],
        used_by: raw?.used_by ?? [],
        used_by_hidden: raw?.used_by_hidden ?? 0,
        used_by_incomplete: raw?.used_by_incomplete,
      }
    },
  })
}

/** The query parameters of a delete that also cleans up kinds. */
export function cleanupParams(kinds: readonly CleanupKind[]): string[] {
  const list = kinds.filter((k) => k !== 'dns')
  const params: string[] = []
  if (list.length > 0) params.push(`cleanup=${list.join(',')}`)
  if (kinds.includes('dns')) params.push('remove_dns=true')
  return params
}

/** What was asked for but is still there, or may be. */
export function leftovers(results?: RemovalResult[] | null): RemovalResult[] {
  return (results ?? []).filter(
    (r) => r.state !== 'removed' && r.state !== 'scheduled',
  )
}

// ref: 6b447a0cc373

import { useQuery, useQueryClient } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import {
  appEgressKeys,
  fetchAppEgressPolicy,
  type EgressAllowRule,
  type EgressPolicy,
} from './appEgress'
import { deployKeys } from './deploys'
import { useApiMutation } from './useApiMutation'

export interface EgressProposalHost {
  host: string
  port: number
  count: number
  first_seen: string
  last_seen: string
  already_allowed: boolean
}

// Mirrors internal/api's egressProposalResponse wire shape.
export interface EgressProposal {
  app: string
  state: 'off' | 'no_data' | 'watching' | 'ready'
  off_reason?: string
  days: number
  retention_hours: number
  covered_hours: number
  observed_since: string | null
  ready_at: string | null
  warnings: string[]
  hosts: EgressProposalHost[]
  skipped: { name: string; reason_code: string }[]
  truncated: number
  cannot_see: string[]
}

const base = (app: string) => `/api/v1/apps/${encodeURIComponent(app)}`

export function useEgressProposal(app: string) {
  return useQuery({
    queryKey: [...appEgressKeys.detail(app), 'proposal'],
    queryFn: async ({ signal }) => {
      const body = await apiRequest<EgressProposal>(
        `${base(app)}/egress-proposal`,
        { signal, fallbackMessage: 'load egress proposal failed' },
      )
      if (!Array.isArray(body?.hosts))
        throw new Error('egress proposal returned an unknown answer')
      return body
    },
    retry: false,
  })
}

// PUT replaces the whole list, so the stored rules are read fresh and kept.
export function useSaveEgressProposal(app: string) {
  const queryClient = useQueryClient()
  return useApiMutation<EgressPolicy, EgressAllowRule[]>({
    fn: async (added) => {
      const current = await fetchAppEgressPolicy(app)
      return apiRequest<EgressPolicy>(`${base(app)}/egress-policy`, {
        method: 'PUT',
        body: {
          mode: 'allowlist',
          allow: [...(current.allow ?? []), ...added],
        },
        fallbackMessage: 'set egress policy failed',
      })
    },
    invalidate: [
      appEgressKeys.detail(app),
      appEgressKeys.report(app),
      deployKeys.status(app),
    ],
    onSuccess: (updated) => {
      queryClient.setQueryData(appEgressKeys.detail(app), updated)
    },
    meta: { errorToast: false },
  })
}

// ref: 3d8ab5bb3119

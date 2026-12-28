// Query-key factory and fetchers for /api/v1/firewall-rules, mirroring
// queries/notificationChannels.ts's own shared-queryOptions pattern.

import {
  queryOptions,
  useMutation,
  useQueryClient,
  useSuspenseQuery,
} from '@tanstack/react-query'
import type {
  CreateFirewallRuleRequest,
  FirewallRule,
} from '../types/firewallRule'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'

export const firewallRuleKeys = {
  all: ['firewall-rules'] as const,
  list: () => [...firewallRuleKeys.all, 'list'] as const,
}

export async function fetchFirewallRules(
  signal?: AbortSignal,
): Promise<FirewallRule[]> {
  return (
    (await apiRequest<FirewallRule[] | null>('/api/v1/firewall-rules', {
      fallbackMessage: 'fetch firewall rules failed',
      signal,
    })) ?? []
  )
}

export function firewallRuleListQueryOptions() {
  return queryOptions({
    queryKey: firewallRuleKeys.list(),
    queryFn: ({ signal }) => fetchFirewallRules(signal),
  })
}

export function useFirewallRules() {
  return useSuspenseQuery(firewallRuleListQueryOptions())
}

export async function createFirewallRule(
  req: CreateFirewallRuleRequest,
): Promise<FirewallRule> {
  return apiRequest<FirewallRule>('/api/v1/firewall-rules', {
    method: 'POST',
    body: req,
    fallbackMessage: 'create firewall rule failed',
  })
}

export function useCreateFirewallRule() {
  const queryClient = useQueryClient()
  return useMutation<FirewallRule, ApiError, CreateFirewallRuleRequest>({
    mutationFn: createFirewallRule,
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: firewallRuleKeys.list() })
    },
  })
}

export async function deleteFirewallRule(id: string): Promise<void> {
  const res = await fetch(`/api/v1/firewall-rules/${encodeURIComponent(id)}`, {
    method: 'DELETE',
  })
  if (res.status === 204) {
    return
  }
  throw new ApiError(
    res.status,
    await readErrorMessage(res, `delete firewall rule failed: ${res.status}`),
  )
}

export function useDeleteFirewallRule() {
  const queryClient = useQueryClient()
  return useMutation<void, ApiError, string>({
    mutationFn: deleteFirewallRule,
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: firewallRuleKeys.list() })
    },
  })
}

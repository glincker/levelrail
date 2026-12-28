import { queryOptions } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

export interface AgentBudget {
  max_deploys_per_day: number
  max_deletes_per_day: number
  used_deploys: number
  used_deletes: number
  day: string
  resets_at: string
  on_exceed: AgentOnExceed
}

export const AGENT_ON_EXCEED = ['refuse', 'hold'] as const
export type AgentOnExceed = (typeof AGENT_ON_EXCEED)[number]

export function isAgentOnExceed(v: unknown): v is AgentOnExceed {
  return AGENT_ON_EXCEED.some((o) => o === v)
}

export const agentBudgetKeys = {
  one: (id: string) => ['agent-budget', id] as const,
}

const path = (id: string) => `/api/v1/agents/${encodeURIComponent(id)}/budget`

export function agentBudgetQueryOptions(id: string) {
  return queryOptions({
    queryKey: agentBudgetKeys.one(id),
    queryFn: async ({ signal }): Promise<AgentBudget> => {
      return apiRequest<AgentBudget>(path(id), {
        fallbackMessage: 'fetch agent budget failed',
        signal,
      })
    },
  })
}

export function useSetAgentBudget(id: string) {
  return useApiMutation({
    fn: async (caps: {
      max_deploys_per_day: number
      max_deletes_per_day: number
      on_exceed?: AgentOnExceed
    }): Promise<AgentBudget> => {
      return apiRequest<AgentBudget>(path(id), {
        method: 'PUT',
        body: caps,
        fallbackMessage: 'set agent budget failed',
      })
    },
    meta: { errorToast: false },
    invalidate: [agentBudgetKeys.one(id)],
  })
}

// ref: f2af6550940c

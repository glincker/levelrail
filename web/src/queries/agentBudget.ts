import { queryOptions } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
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
    queryFn: async (): Promise<AgentBudget> => {
      const res = await fetch(path(id))
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(
            res,
            `fetch agent budget failed: ${res.status}`,
          ),
        )
      }
      return (await res.json()) as AgentBudget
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
      const res = await fetch(path(id), {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(caps),
      })
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `set agent budget failed: ${res.status}`),
        )
      }
      return (await res.json()) as AgentBudget
    },
    meta: { errorToast: false },
    invalidate: [agentBudgetKeys.one(id)],
  })
}

// ref: f2af6550940c

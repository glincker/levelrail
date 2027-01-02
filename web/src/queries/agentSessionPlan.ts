// What reversing each sitting of one agent would take (internal/api/agent_session_plan.go).
import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

export interface AgentSessionStep {
  created_at: string
  method: string
  path: string
  risk?: string
  reversal: 'exact' | 'restore point' | 'none'
  /** CLI arguments that reverse the step, without the program name. */
  command?: string
  note?: string
}

/** Step and covers index the sitting's steps. */
export interface AgentUndoAction {
  step: number
  covers: number[]
}

export type AgentUndoBlockedCode =
  | 'incomplete_history'
  | 'unknown_resource'
  | 'unknown_time'
  | 'later_change'
  | 'unmatched_change'
  | 'irreversible'
  | 'no_start_state'
  | 'reused'
  | 'deleted'

export interface AgentSitting {
  started_at: string
  ended_at: string
  steps: AgentSessionStep[]
  order: AgentUndoAction[]
  skipped: { step: number; by: number }[]
  blocked: { step: number; code: AgentUndoBlockedCode; reason: string }[]
}

export interface AgentSessionPlan {
  grouping: string
  sessions: AgentSitting[]
  truncated: boolean
}

export function useAgentSessionPlan(id: string) {
  return useQuery({
    queryKey: ['agent-session-plan', id] as const,
    queryFn: ({ signal }) =>
      apiRequest<AgentSessionPlan>(
        `/api/v1/agents/${encodeURIComponent(id)}/session-plan`,
        { fallbackMessage: 'fetch agent session plan failed', signal },
      ),
    retry: false,
  })
}

// ref: c1f243a71f7a

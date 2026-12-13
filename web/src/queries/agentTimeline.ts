import { useInfiniteQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import {
  buildAuditLogParams,
  sinceForRange,
  type AgentActivityEntry,
  type AuditRange,
} from './auditLog'

export interface AgentUndo {
  kind: 'rollback' | 'restore'
  method: string
  path: string
  target_id?: string
}

export type AgentRisk = 'deploy' | 'rollback' | 'delete' | 'config'

export interface AgentTimelineEntry extends AgentActivityEntry {
  risk?: AgentRisk
  undo?: AgentUndo
}

export const AGENT_TIMELINE_PAGE = 50

export const agentTimelineKeys = {
  list: (id: string, range: AuditRange | undefined) =>
    ['agent-timeline', id, range ?? null] as const,
}

async function fetchTimeline(
  id: string,
  range: AuditRange | undefined,
  before: string | undefined,
): Promise<AgentTimelineEntry[]> {
  const qs = buildAuditLogParams({
    limit: AGENT_TIMELINE_PAGE,
    before,
    since: sinceForRange(range),
  }).toString()
  const res = await fetch(
    `/api/v1/agents/${encodeURIComponent(id)}/timeline?${qs}`,
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `fetch agent timeline failed: ${res.status}`),
    )
  }
  return ((await res.json()) as AgentTimelineEntry[] | null) ?? []
}

export function useAgentTimeline(id: string, range: AuditRange | undefined) {
  return useInfiniteQuery({
    queryKey: agentTimelineKeys.list(id, range),
    queryFn: ({ pageParam }) => fetchTimeline(id, range, pageParam),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) =>
      last.length < AGENT_TIMELINE_PAGE
        ? undefined
        : last[last.length - 1]?.created_at,
  })
}

// ref: 28a5e776dc48

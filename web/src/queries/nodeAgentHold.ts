// Per-node hold on agent updates (internal/api/node_agent_update_policy.go).
import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { nodeInsightKeys } from './nodeInsight'
import { runtimeSettingsKeys } from './runtimeSettings'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

export const nodeAgentHoldKeys = {
  one: (id: string) => ['node-agent-hold', id] as const,
}

const url = (id: string) =>
  `/api/v1/nodes/${encodeURIComponent(id)}/agent-update`

async function request(path: string, init?: RequestInit): Promise<Response> {
  const res = await fetch(path, init)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `agent update hold failed: ${res.status}`),
    )
  }
  return res
}

export function useNodeAgentHeld(id: string, enabled: boolean) {
  const decision = useQuery({
    queryKey: nodeAgentHoldKeys.one(id),
    queryFn: async ({ signal }) =>
      (await (
        await request(url(id), { signal: readSignal(signal) })
      ).json()) as { held?: boolean },
    enabled,
    retry: false,
  })
  return {
    held: Boolean(decision.data?.held),
    isSuccess: decision.isSuccess,
    error: decision.error,
  }
}

export function useSetNodeAgentHold(id: string) {
  return useApiMutation<void, boolean>({
    fn: async (hold) => {
      await request(`${url(id)}/hold`, { method: hold ? 'POST' : 'DELETE' })
    },
    invalidate: [
      nodeAgentHoldKeys.one(id),
      runtimeSettingsKeys.all,
      nodeInsightKeys.skew(),
    ],
  })
}

// ref: d71bc660efc7

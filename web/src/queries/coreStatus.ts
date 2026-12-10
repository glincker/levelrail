import { queryOptions, useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'

export type EngineState =
  | 'builtin'
  | 'starting'
  | 'active'
  | 'frozen'
  | 'incompatible'
  | 'verification_failed'

export interface CoreServiceUsage {
  name: string
  served_by_engine: number
  fell_back: number
  refused: number
  last_decision_at?: string
}

export interface CoreStatus {
  mode: string
  engine: EngineState
  engine_version?: string
  protocol_version: number
  last_error?: string
  multi_node: boolean
  protocol_minor?: number
  services?: CoreServiceUsage[]
  warnings?: string[]
}

const CORE_STATUS_POLL_MS = 30_000

export async function fetchCoreStatus(): Promise<CoreStatus> {
  const res = await fetch('/api/v1/system/core')
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(
        res,
        `fetch decision engine status failed: ${res.status}`,
      ),
    )
  }
  return (await res.json()) as CoreStatus
}

export function coreStatusQueryOptions() {
  return queryOptions({
    queryKey: ['core-status'] as const,
    queryFn: fetchCoreStatus,
    staleTime: 15_000,
  })
}

export function useCoreStatus() {
  return useQuery({
    ...coreStatusQueryOptions(),
    retry: false,
    refetchInterval: CORE_STATUS_POLL_MS,
    refetchIntervalInBackground: false,
  })
}

// ref: ebb599fd912f

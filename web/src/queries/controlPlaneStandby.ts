import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

// Status changes on the server's own schedule, so the open page re-reads it.
const POLL_MS = 15_000
const URL = '/api/v1/system/control-plane-standby'

export type ControlPlaneStandbyState =
  'off' | 'not_configured' | 'pending' | 'fresh' | 'stale' | 'failed'

export interface ControlPlaneStandby {
  state: ControlPlaneStandbyState
  target_id: string
  interval_seconds: number
  stale_after_seconds: number
  last_sync_at?: string
  last_ship_at?: string
  size_bytes?: number
  object_key?: string
  error?: string
}

export interface ControlPlaneStandbyRequest {
  target_id?: string
  interval?: string
  stale_after?: string
}

const key = ['control-plane-standby'] as const

async function request(init?: RequestInit): Promise<ControlPlaneStandby> {
  const res = await fetch(URL, init)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `standby copy failed: ${res.status}`),
    )
  }
  return (await res.json()) as ControlPlaneStandby
}

export function useControlPlaneStandby() {
  return useQuery({
    queryKey: key,
    queryFn: ({ signal }) => request({ signal: readSignal(signal) }),
    retry: false,
    refetchInterval: POLL_MS,
  })
}

export function useSetControlPlaneStandby() {
  return useApiMutation<ControlPlaneStandby, ControlPlaneStandbyRequest>({
    fn: (body) =>
      request({
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(body),
      }),
    invalidate: [[...key]],
  })
}

// ref: c49a56e00465

// MongoDB oplog capture, GET/POST/DELETE /api/v1/databases/{name}/oplog-capture
// (internal/api/oplog_capture.go).

import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

export interface OplogCapture {
  engine: string
  enabled: boolean
  enabled_at?: string
  target_id?: string
  retention_days?: number
  restore_available: boolean
  captured_start?: string
  captured_end?: string
  gaps?: { from: string; to: string }[]
  window_error?: string
  shipping?: {
    last_attempt_at?: string
    last_success_at?: string
    last_error?: string
  }
}

export interface EnableOplogCaptureRequest {
  target_id: string
  retention_days?: number
}

export const oplogCaptureKeys = {
  detail: (database: string) =>
    ['databases', database, 'oplog-capture'] as const,
}

const POLL_INTERVAL_MS = 15_000

async function request(
  database: string,
  init?: RequestInit,
): Promise<OplogCapture> {
  const res = await fetch(
    `/api/v1/databases/${encodeURIComponent(database)}/oplog-capture`,
    init,
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `oplog capture failed: ${res.status}`),
    )
  }
  return (await res.json()) as OplogCapture
}

export function useOplogCapture(database: string, enabled = true) {
  return useQuery({
    enabled,
    queryKey: oplogCaptureKeys.detail(database),
    queryFn: ({ signal }) => request(database, { signal: readSignal(signal) }),
    refetchInterval: (query) =>
      query.state.data?.enabled ? POLL_INTERVAL_MS : false,
  })
}

export function useEnableOplogCapture(database: string) {
  const queryClient = useQueryClient()
  return useApiMutation<OplogCapture, EnableOplogCaptureRequest>({
    fn: (req) =>
      request(database, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(req),
      }),
    invalidate: [],
    onSuccess: (record) => {
      queryClient.setQueryData(oplogCaptureKeys.detail(database), record)
    },
  })
}

export function useDisableOplogCapture(database: string) {
  const queryClient = useQueryClient()
  return useApiMutation<OplogCapture>({
    fn: () => request(database, { method: 'DELETE' }),
    invalidate: [],
    onSuccess: (record) => {
      queryClient.setQueryData(oplogCaptureKeys.detail(database), record)
    },
  })
}

// ref: 648e9d14c0f4

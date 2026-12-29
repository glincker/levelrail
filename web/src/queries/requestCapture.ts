import { useQuery, useQueryClient } from '@tanstack/react-query'
import type {
  CapturedDetail,
  ReplayResult,
  RequestCapture,
} from '../types/requestCapture'
import { ApiError, readErrorMessage, shouldRetryQuery } from '../lib/apiError'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

const POLL_MS = 3000
// Captured traffic is sensitive: drop it from memory soon after it leaves the screen.
const LIST_GC_MS = 10_000

export const requestCaptureKeys = {
  list: (app: string) => ['request-capture', app] as const,
  details: (app: string) => ['request-capture-detail', app] as const,
  detail: (app: string, id: string) =>
    [...requestCaptureKeys.details(app), id] as const,
}

function captureUrl(app: string): string {
  return `/api/v1/apps/${encodeURIComponent(app)}/request-capture`
}

function requestUrl(app: string, id: string): string {
  return `${captureUrl(app)}/requests/${encodeURIComponent(id)}`
}

async function send<T>(url: string, init?: RequestInit): Promise<T> {
  const res = await fetch(url, init)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `request capture: ${res.status}`),
    )
  }
  return (await res.json()) as T
}

export function useRequestCapture(app: string) {
  return useQuery<RequestCapture>({
    queryKey: requestCaptureKeys.list(app),
    queryFn: ({ signal }) =>
      send<RequestCapture>(captureUrl(app), { signal: readSignal(signal) }),
    gcTime: LIST_GC_MS,
    retry: (count, error) =>
      !(error instanceof ApiError && error.status < 500) &&
      shouldRetryQuery(count, error),
    refetchInterval: (query) =>
      query.state.data?.capture.active ? POLL_MS : false,
  })
}

export function useCapturedRequest(app: string, id: string) {
  return useQuery<CapturedDetail>({
    queryKey: requestCaptureKeys.detail(app, id),
    queryFn: ({ signal }) =>
      send<CapturedDetail>(requestUrl(app, id), { signal: readSignal(signal) }),
    gcTime: 0,
    staleTime: Infinity,
    retry: false,
  })
}

export function useStartCapture(app: string) {
  const queryClient = useQueryClient()
  return useApiMutation<RequestCapture, number>({
    // 0 means the server's configured default duration.
    fn: (seconds) =>
      send<RequestCapture>(captureUrl(app), {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(seconds > 0 ? { duration_seconds: seconds } : {}),
      }),
    invalidate: [],
    onSuccess: (data) => {
      queryClient.setQueryData(requestCaptureKeys.list(app), data)
    },
  })
}

export function useStopCapture(app: string) {
  const queryClient = useQueryClient()
  return useApiMutation<RequestCapture>({
    fn: () => send<RequestCapture>(captureUrl(app), { method: 'DELETE' }),
    invalidate: [],
    onSuccess: (data) => {
      queryClient.removeQueries({ queryKey: requestCaptureKeys.details(app) })
      queryClient.setQueryData(requestCaptureKeys.list(app), data)
    },
  })
}

// The response goes to the caller, not the mutation cache, which would keep the body.
export function useReplayRequest(
  app: string,
  id: string,
  onResult: (result: ReplayResult) => void,
) {
  return useApiMutation({
    fn: async () => {
      onResult(
        await send<ReplayResult>(`${requestUrl(app, id)}/replay`, {
          method: 'POST',
        }),
      )
    },
    invalidate: [requestCaptureKeys.list(app)],
  })
}

// ref: 5cbcd7e0e0f2

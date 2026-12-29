import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { apiRequest, readSignal } from '../lib/apiRequest'
import type {
  CreateMonitorInput,
  Monitor,
  MonitorResults,
  UpdateMonitorInput,
} from '../types/monitor'
import { pollMs } from '../lib/pollTier'

export const monitorKeys = {
  all: ['monitors'] as const,
  list: () => [...monitorKeys.all, 'list'] as const,
  results: (id: string) => [...monitorKeys.all, 'results', id] as const,
}

// 404/501 mean monitors are off; null keeps the section hidden.
export async function fetchMonitors(
  signal?: AbortSignal,
): Promise<Monitor[] | null> {
  const res = await fetch('/api/v1/monitors', { signal: readSignal(signal) })
  if (res.status === 404 || res.status === 501) return null
  if (!res.ok) throw new Error(`fetch monitors failed: ${res.status}`)
  return ((await res.json()) as Monitor[] | null) ?? []
}

export async function fetchMonitorResults(
  id: string,
  signal?: AbortSignal,
): Promise<MonitorResults> {
  const res = await fetch(
    `/api/v1/monitors/${encodeURIComponent(id)}/results?window=24h&limit=50`,
    { signal: readSignal(signal) },
  )
  if (!res.ok) throw new Error(`fetch monitor results failed: ${res.status}`)
  return (await res.json()) as MonitorResults
}

export function useMonitors() {
  return useQuery({
    queryKey: monitorKeys.list(),
    queryFn: ({ signal }) => fetchMonitors(signal),
    retry: false,
  })
}

// enabled lets a list defer the per-row request until the row is on screen.
export function useMonitorResults(id: string, enabled = true) {
  return useQuery({
    queryKey: monitorKeys.results(id),
    queryFn: ({ signal }) => fetchMonitorResults(id, signal),
    retry: false,
    enabled,
    refetchInterval: pollMs('idle'),
  })
}

export function useCreateMonitor() {
  const queryClient = useQueryClient()
  return useMutation<Monitor, ApiError, CreateMonitorInput>({
    mutationFn: async (input) => {
      return apiRequest<Monitor>('/api/v1/monitors', {
        method: 'POST',
        body: input,
        fallbackMessage: 'create monitor failed',
      })
    },
    onSettled: () => {
      void queryClient.invalidateQueries({ queryKey: monitorKeys.all })
    },
  })
}

export function useDeleteMonitor() {
  const queryClient = useQueryClient()
  return useMutation<void, ApiError, string>({
    mutationFn: async (id) => {
      const res = await fetch(`/api/v1/monitors/${encodeURIComponent(id)}`, {
        method: 'DELETE',
      })
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `delete monitor failed: ${res.status}`),
        )
      }
    },
    onSettled: () => {
      void queryClient.invalidateQueries({ queryKey: monitorKeys.all })
    },
  })
}

export function useRotateMonitorToken() {
  const queryClient = useQueryClient()
  return useMutation<Monitor, ApiError, string>({
    mutationFn: async (id) => {
      return apiRequest<Monitor>(
        `/api/v1/monitors/${encodeURIComponent(id)}/rotate-token`,
        { method: 'POST', fallbackMessage: 'rotate token failed' },
      )
    },
    onSettled: () => {
      void queryClient.invalidateQueries({ queryKey: monitorKeys.all })
    },
  })
}

export function useUpdateMonitor() {
  const queryClient = useQueryClient()
  return useMutation<
    Monitor,
    ApiError,
    { id: string; input: UpdateMonitorInput }
  >({
    mutationFn: async ({ id, input }) => {
      return apiRequest<Monitor>(`/api/v1/monitors/${encodeURIComponent(id)}`, {
        method: 'PATCH',
        body: input,
        fallbackMessage: 'update monitor failed',
      })
    },
    onSettled: () => {
      void queryClient.invalidateQueries({ queryKey: monitorKeys.all })
    },
  })
}

import { queryOptions } from '@tanstack/react-query'
import { useApiMutation } from './useApiMutation'
import { apiRequest } from '@/lib/apiRequest'

export interface BootstrapScript {
  id: string
  name: string
  body?: string
  size_bytes: number
  created_at: string
  updated_at: string
}

export interface BootstrapLimits {
  max_bytes: number
  max_count: number
}

const BASE = '/api/v1/bootstrap-scripts'
const KEY = ['bootstrap-scripts'] as const

export function bootstrapScriptsQueryOptions() {
  return queryOptions({
    queryKey: KEY,
    queryFn: async ({ signal }): Promise<BootstrapScript[]> => {
      return (
        (await apiRequest<BootstrapScript[] | null>(BASE, {
          signal,
          fallbackMessage: 'fetch bootstrap scripts failed',
        })) ?? []
      )
    },
  })
}

export function bootstrapLimitsQueryOptions() {
  return queryOptions({
    queryKey: [...KEY, 'limits'] as const,
    queryFn: async ({ signal }): Promise<BootstrapLimits> => {
      return apiRequest<BootstrapLimits>(`${BASE}/limits`, {
        signal,
        fallbackMessage: 'fetch bootstrap limits failed',
      })
    },
  })
}

export async function fetchBootstrapScript(
  id: string,
): Promise<BootstrapScript> {
  return apiRequest<BootstrapScript>(`${BASE}/${encodeURIComponent(id)}`, {
    fallbackMessage: 'fetch script failed',
  })
}

export interface SaveScriptVars {
  id?: string
  name: string
  body: string
}

export function useSaveBootstrapScript() {
  return useApiMutation({
    fn: async ({ id, name, body }: SaveScriptVars) => {
      await apiRequest(id ? `${BASE}/${encodeURIComponent(id)}` : BASE, {
        method: id ? 'PUT' : 'POST',
        body: { name, body },
        fallbackMessage: 'save script failed',
      })
    },
    invalidate: [KEY],
  })
}

export function useDeleteBootstrapScript() {
  return useApiMutation({
    fn: async (id: string) => {
      await apiRequest(`${BASE}/${encodeURIComponent(id)}`, {
        method: 'DELETE',
        fallbackMessage: 'delete script failed',
      })
    },
    invalidate: [KEY],
  })
}

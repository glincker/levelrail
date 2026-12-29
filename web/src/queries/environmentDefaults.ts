import { queryOptions } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { useApiMutation } from './useApiMutation'
import { methodSignal } from '../lib/apiRequest'

export interface EnvironmentDefaults {
  environment_id: string
  name: string
  memory_mb: number
  cpu: number
  request_memory_mb: number
  request_cpu: number
  can_manage: boolean
}

export type EnvironmentDefaultsInput = Partial<
  Omit<EnvironmentDefaults, 'environment_id' | 'name' | 'can_manage'>
>

export const environmentDefaultsKeys = {
  all: ['environment-defaults'] as const,
  one: (id: string) => [...environmentDefaultsKeys.all, id] as const,
}

const path = (id: string) =>
  `/api/v1/environments/${encodeURIComponent(id)}/defaults`

async function request<T>(
  method: string,
  url: string,
  body?: unknown,
  signal?: AbortSignal,
): Promise<T> {
  const res = await fetch(url, {
    method,
    headers:
      body === undefined ? undefined : { 'Content-Type': 'application/json' },
    body: body === undefined ? undefined : JSON.stringify(body),
    signal: methodSignal(method, signal),
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${method} ${url} failed: ${res.status}`),
    )
  }
  return (await res.json()) as T
}

export function environmentDefaultsQueryOptions(id: string) {
  return queryOptions({
    queryKey: environmentDefaultsKeys.one(id),
    queryFn: ({ signal }) =>
      request<EnvironmentDefaults>('GET', path(id), undefined, signal),
    enabled: id !== '',
  })
}

export function useSetEnvironmentDefaults(id: string) {
  return useApiMutation({
    fn: (input: EnvironmentDefaultsInput) =>
      request<EnvironmentDefaults>('PUT', path(id), input),
    invalidate: [environmentDefaultsKeys.all],
  })
}

export function useClearEnvironmentDefaults(id: string) {
  return useApiMutation({
    fn: () => request<EnvironmentDefaults>('DELETE', path(id)),
    invalidate: [environmentDefaultsKeys.all],
  })
}

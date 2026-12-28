// Query keys, fetchers and mutations for /api/v1/models and /api/v1/gpus
// (internal/api/models.go).

import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { isModelSettling } from '../lib/models'
import type {
  CreateModelRequest,
  CreateModelResponse,
  GpuNode,
  ModelResidency,
  ModelResource,
} from '../types/models'
import { pollMs } from '@/lib/pollTier'
import { readSignal } from '../lib/apiRequest'

export const modelKeys = {
  all: ['models'] as const,
  list: () => [...modelKeys.all, 'list'] as const,
  gpus: () => [...modelKeys.all, 'gpus'] as const,
  detail: (name: string) => [...modelKeys.all, 'detail', name] as const,
}

const SETTLING_REFETCH_MS = pollMs('live')
const GPU_REFETCH_MS = pollMs('steady')

export async function requestJson<T>(
  url: string,
  init: RequestInit | undefined,
  what: string,
): Promise<T> {
  const res = await fetch(url, init)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${what} failed: ${res.status}`),
    )
  }
  return (await res.json()) as T
}

export async function requestVoid(
  url: string,
  init: RequestInit,
  what: string,
): Promise<void> {
  const res = await fetch(url, init)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${what} failed: ${res.status}`),
    )
  }
}

export function fetchModels(signal?: AbortSignal): Promise<ModelResource[]> {
  return requestJson<ModelResource[]>(
    '/api/v1/models',
    { signal: readSignal(signal) },
    'fetch models',
  )
}

export function modelListQueryOptions() {
  return queryOptions({
    queryKey: modelKeys.list(),
    queryFn: ({ signal }) => fetchModels(signal),
    // Poll quickly only while something is downloading, loading or being
    // removed, so an idle page costs nothing.
    refetchInterval: (query) =>
      query.state.data && isModelSettling(query.state.data)
        ? SETTLING_REFETCH_MS
        : false,
  })
}

export function useModels() {
  return useQuery(modelListQueryOptions())
}

export function modelDetailQueryOptions(name: string) {
  return queryOptions({
    queryKey: modelKeys.detail(name),
    queryFn: ({ signal }) =>
      requestJson<ModelResource>(
        `/api/v1/models/${encodeURIComponent(name)}`,
        { signal: readSignal(signal) },
        'fetch model',
      ),
    refetchInterval: (query) =>
      query.state.data && isModelSettling([query.state.data])
        ? SETTLING_REFETCH_MS
        : false,
  })
}

export function useModel(name: string) {
  return useQuery(modelDetailQueryOptions(name))
}

export function fetchGpuNodes(signal?: AbortSignal): Promise<GpuNode[]> {
  return requestJson<GpuNode[]>(
    '/api/v1/gpus',
    { signal: readSignal(signal) },
    'fetch gpu nodes',
  )
}

export function useGpuNodes() {
  return useQuery({
    queryKey: modelKeys.gpus(),
    queryFn: ({ signal }) => fetchGpuNodes(signal),
    refetchInterval: GPU_REFETCH_MS,
  })
}

export function useCreateModel() {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: (req: CreateModelRequest) =>
      requestJson<CreateModelResponse>(
        '/api/v1/models',
        {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(req),
        },
        'deploy model',
      ),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: modelKeys.all })
    },
  })
}

function useModelAction(
  what: string,
  build: (name: string) => { url: string; init: RequestInit },
) {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (name: string) => {
      const { url, init } = build(name)
      return requestVoid(url, init, what)
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: modelKeys.all })
    },
  })
}

export function useDeleteModel() {
  return useModelAction('delete model', (name) => ({
    url: `/api/v1/models/${encodeURIComponent(name)}`,
    init: { method: 'DELETE' },
  }))
}

export function useRestartModel() {
  return useModelAction('restart model', (name) => ({
    url: `/api/v1/models/${encodeURIComponent(name)}/restart`,
    init: { method: 'POST' },
  }))
}

export function useRotateModelApiKey() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (name: string) =>
      requestJson<{ api_key: string }>(
        `/api/v1/models/${encodeURIComponent(name)}/api-key`,
        { method: 'POST' },
        'rotate api key',
      ),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: modelKeys.all })
    },
  })
}

// The token is write-only: no query ever reads it back, and nothing caches it.
export function useSetModelHfToken(name: string) {
  const queryClient = useQueryClient()
  return useMutation<void, ApiError, string>({
    meta: { errorToast: false },
    gcTime: 0,
    mutationFn: (token) =>
      requestVoid(
        `/api/v1/models/${encodeURIComponent(name)}/hf-token`,
        {
          method: 'PUT',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ hf_token: token }),
        },
        'replace huggingface token',
      ),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: modelKeys.all })
    },
  })
}

export function useSetModelResidency() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (v: {
      name: string
      residency: ModelResidency
      idleTtlSeconds: number
    }) =>
      requestVoid(
        `/api/v1/models/${encodeURIComponent(v.name)}/residency`,
        {
          method: 'PUT',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({
            residency: v.residency,
            idle_ttl_seconds: v.idleTtlSeconds,
          }),
        },
        'set residency',
      ),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: modelKeys.all })
    },
  })
}

export function useSetModelSwapGroup() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (v: { name: string; swapGroup: string }) =>
      requestVoid(
        `/api/v1/models/${encodeURIComponent(v.name)}/swap-group`,
        {
          method: 'PUT',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ swap_group: v.swapGroup }),
        },
        'set swap group',
      ),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: modelKeys.all })
    },
  })
}

export function useWakeModel() {
  return useModelAction('wake model', (name) => ({
    url: `/api/v1/models/${encodeURIComponent(name)}/wake`,
    init: { method: 'POST' },
  }))
}

export function useSleepModel() {
  return useModelAction('sleep model', (name) => ({
    url: `/api/v1/models/${encodeURIComponent(name)}/sleep`,
    init: { method: 'POST' },
  }))
}

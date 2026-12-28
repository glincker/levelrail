import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

export type DockerGuardMode = 'off' | 'audit' | 'enforce'

export interface DockerGuardRuleSummary {
  rule: string
  denied: number
  would_deny: number
  last_seen: string
  last_path: string
}

// Matches internal/api's dockerGuardResource.
export interface DockerGuardStatus {
  mode: DockerGuardMode
  source: 'env' | 'settings' | 'default'
  effective: DockerGuardMode
  running: boolean
  socket?: string
  upstream?: string
  restart_required: boolean
  config_error?: string
  start_error?: string
  audit_since?: string
  rules: string[]
  configured: boolean
  window_seconds: number
  window: DockerGuardRuleSummary[]
  would_deny_total: number
  denied_total: number
  ready_to_enforce: boolean
  window_error?: string
}

export const dockerGuardKeys = {
  all: ['docker-guard'] as const,
}

async function fetchDockerGuard(
  signal?: AbortSignal,
): Promise<DockerGuardStatus> {
  return apiRequest<DockerGuardStatus>('/api/v1/system/docker-guard', {
    fallbackMessage: 'fetch docker guard failed',
    signal,
  })
}

export function dockerGuardQueryOptions() {
  return queryOptions({
    queryKey: dockerGuardKeys.all,
    queryFn: ({ signal }) => fetchDockerGuard(signal),
    staleTime: 10_000,
  })
}

export function useDockerGuard() {
  return useQuery(dockerGuardQueryOptions())
}

async function updateDockerGuard(
  mode: DockerGuardMode,
): Promise<DockerGuardStatus> {
  return apiRequest<DockerGuardStatus>('/api/v1/system/docker-guard', {
    method: 'PUT',
    body: { mode },
    fallbackMessage: 'update docker guard failed',
  })
}

export function useUpdateDockerGuard() {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: updateDockerGuard,
    onSuccess: (data) => {
      queryClient.setQueryData(dockerGuardKeys.all, data)
    },
  })
}

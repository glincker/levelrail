import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { networkTopologyKeys } from './networkTopology'

export type MeshCheckStatus = 'pass' | 'warn' | 'fail'

export interface MeshCheck {
  id: string
  status: MeshCheckStatus
  detail: string
  hint?: string
}

// Matches internal/api's meshSettingsResource.
export interface MeshSettings {
  configured: boolean
  effective: boolean
  source: 'env' | 'settings' | 'profile' | 'default'
  env_var: string
  restart_required: boolean
  restart_hint?: string
  remote_nodes: number
  // host:port new agents dial; matches the agent certificate.
  agent_addr?: string
  checks: MeshCheck[]
  can_enable: boolean
  start_error?: string
  updated_by?: string
}

export const meshSettingsKeys = {
  all: ['mesh-settings'] as const,
}

async function fetchMeshSettings(signal?: AbortSignal): Promise<MeshSettings> {
  return apiRequest<MeshSettings>('/api/v1/mesh/settings', {
    fallbackMessage: 'fetch mesh settings failed',
    signal,
  })
}

export function meshSettingsQueryOptions() {
  return queryOptions({
    queryKey: meshSettingsKeys.all,
    queryFn: ({ signal }) => fetchMeshSettings(signal),
    staleTime: 10_000,
  })
}

export function useMeshSettings() {
  return useQuery(meshSettingsQueryOptions())
}

interface UpdateMeshSettingsInput {
  enabled?: boolean
  agent_host?: string
  force?: boolean
}

async function updateMeshSettings(
  input: UpdateMeshSettingsInput,
): Promise<MeshSettings> {
  return apiRequest<MeshSettings>('/api/v1/mesh/settings', {
    method: 'PUT',
    body: input,
    fallbackMessage: 'update mesh settings failed',
  })
}

export function useUpdateMeshSettings() {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: updateMeshSettings,
    onSuccess: (data) => {
      queryClient.setQueryData(meshSettingsKeys.all, data)
      void queryClient.invalidateQueries({ queryKey: networkTopologyKeys.all })
    },
  })
}

import { queryOptions, useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import type { BrandIconName } from '../components/BrandIcon'

export interface FrameworkEnvHint {
  key: string
  description: string
  required: boolean
  secret: boolean
  default?: string
}

export interface FrameworkVolumeHint {
  name: string
  path: string
  purpose: string
}

// Matches internal/frameworks.Preset.
export interface FrameworkPreset {
  id: string
  name: string
  runtime: string
  icon: BrandIconName
  build_type: 'railpack' | 'static' | 'dockerfile'
  output_mode: 'server' | 'standalone' | 'static' | 'jar' | 'binary'
  port: number
  health_path: string
  build_command?: string
  start_command?: string
  ready_timeout?: string
  dockerfile_template: boolean
  env_hints: FrameworkEnvHint[]
  volumes: FrameworkVolumeHint[]
  docs_anchor: string
}

export const frameworkKeys = {
  all: ['frameworks'] as const,
}

async function fetchFrameworks(
  signal?: AbortSignal,
): Promise<FrameworkPreset[]> {
  const body = await apiRequest<{ frameworks: FrameworkPreset[] }>(
    '/api/v1/frameworks',
    { fallbackMessage: 'list frameworks failed', signal },
  )
  return body.frameworks
}

export function frameworksQueryOptions() {
  return queryOptions({
    queryKey: frameworkKeys.all,
    queryFn: ({ signal }) => fetchFrameworks(signal),
    staleTime: 5 * 60 * 1000,
  })
}

export function useFrameworks() {
  return useQuery(frameworksQueryOptions())
}

export async function fetchFrameworkDockerfile(id: string): Promise<string> {
  const body = await apiRequest<{ dockerfile: string }>(
    `/api/v1/frameworks/${encodeURIComponent(id)}/dockerfile`,
    { fallbackMessage: 'get dockerfile failed' },
  )
  return body.dockerfile
}

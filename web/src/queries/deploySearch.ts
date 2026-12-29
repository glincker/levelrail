import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import type { Deployment } from '../types/deployment'

export interface DeployFindEntry {
  app: string
  project_id: string
  environment: string
  environment_id: string
  state: string
  match: Deployment | null
  live: Deployment | null
  promote_to: { environment: string; environment_id: string; app: string }[]
}

export interface DeployFindResult {
  ref: string
  summary: string
  entries: DeployFindEntry[]
}

async function fetchDeployFind(
  ref: string,
  signal?: AbortSignal,
): Promise<DeployFindResult> {
  return apiRequest<DeployFindResult>(
    `/api/v1/deployments/find?${new URLSearchParams({ ref }).toString()}`,
    { fallbackMessage: 'find deploys failed', signal },
  )
}

export function useDeployFind(ref: string) {
  return useQuery({
    queryKey: ['deployments', 'find', ref],
    queryFn: ({ signal }) => fetchDeployFind(ref, signal),
    enabled: ref !== '',
  })
}

// ref: 7e9cd5964ae1

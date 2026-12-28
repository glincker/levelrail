import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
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

async function fetchDeployFind(ref: string): Promise<DeployFindResult> {
  const res = await fetch(
    `/api/v1/deployments/find?${new URLSearchParams({ ref }).toString()}`,
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `find deploys failed: ${res.status}`),
    )
  }
  return (await res.json()) as DeployFindResult
}

export function useDeployFind(ref: string) {
  return useQuery({
    queryKey: ['deployments', 'find', ref],
    queryFn: () => fetchDeployFind(ref),
    enabled: ref !== '',
  })
}

// ref: 7e9cd5964ae1

// GET/PUT /api/v1/projects/{id}/supply-chain-policy (internal/api/project_scan_policy.go).

import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'
import type {
  ProjectScanPolicy,
  ProjectScanPolicyWord,
} from '../types/buildAttestation'

export const projectScanPolicyKeys = {
  detail: (projectId: string) =>
    ['projects', projectId, 'supply-chain-policy'] as const,
}

function base(projectId: string): string {
  return `/api/v1/projects/${encodeURIComponent(projectId)}/supply-chain-policy`
}

export function useProjectScanPolicy(projectId: string) {
  return useQuery({
    queryKey: projectScanPolicyKeys.detail(projectId),
    queryFn: ({ signal }) =>
      apiRequest<ProjectScanPolicy>(base(projectId), {
        signal,
        fallbackMessage: 'load scan policy failed',
      }),
    retry: false,
  })
}

export function useSaveProjectScanPolicy(projectId: string) {
  return useApiMutation<ProjectScanPolicy, ProjectScanPolicyWord>({
    meta: { errorToast: false },
    invalidate: [projectScanPolicyKeys.detail(projectId)],
    fn: (policy) =>
      apiRequest<ProjectScanPolicy>(base(projectId), {
        method: 'PUT',
        body: { policy },
        fallbackMessage: 'save scan policy failed',
      }),
  })
}

// ref: f0efe9ea8e09

// Matches internal/api/project_services.go: service graph and ordered deploy plans.
import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { appKeys } from './apps'
import { projectKeys } from './projects'
import { useApiMutation } from './useApiMutation'

export interface ProjectServiceNode {
  ref: string
  kind: 'app' | 'database'
  name: string
  health: { label: string; variant: 'muted' | 'destructive' | 'success' }
  replicas?: number
  dns_names: string[]
}

export interface ProjectServiceEdge {
  from: string
  to: string
  kind: 'start_after' | 'env'
}

export interface ProjectServices {
  nodes: ProjectServiceNode[] | null
  edges: ProjectServiceEdge[] | null
}

export interface ProjectPlanStep {
  ref: string
  kind: string
  name: string
  level: number
  action: string
  changes?: ProjectStepChanges
}

export interface ProjectValueChange {
  from: string
  to: string
}

// Key names only, never values.
export interface ProjectStepChanges {
  image?: ProjectValueChange
  ports?: ProjectValueChange
  env_added?: string[]
  env_removed?: string[]
  env_changed?: string[]
}

export interface ProjectRunOutcome {
  ref: string
  status: string
  error?: string
}

export interface ProjectRunResult {
  action: string
  steps: ProjectRunOutcome[] | null
  failed?: string
  rolled_back?: string[] | null
  ok: boolean
}

export interface ProjectRunResponse {
  plan: ProjectPlanStep[] | null
  result?: ProjectRunResult
  dry_run: boolean
}

export type ProjectRunAction = 'deploy' | 'rollback'

export const projectServicesKeys = {
  list: (id: string) => [...projectKeys.detail(id), 'services'] as const,
}

const base = (id: string) => `/api/v1/projects/${encodeURIComponent(id)}`

export function useProjectServices(id: string) {
  return useQuery({
    queryKey: projectServicesKeys.list(id),
    queryFn: ({ signal }) =>
      apiRequest<ProjectServices>(`${base(id)}/services`, {
        fallbackMessage: 'fetch project services failed',
        signal,
      }),
  })
}

// No body is a dry run that returns the plan; apply:true runs it.
export function useProjectRun(id: string) {
  return useApiMutation<
    ProjectRunResponse,
    { action: ProjectRunAction; apply: boolean }
  >({
    fn: ({ action, apply }) =>
      apiRequest<ProjectRunResponse>(`${base(id)}/${action}`, {
        method: 'POST',
        ...(apply ? { body: { apply: true } } : {}),
        fallbackMessage: `project ${action} failed`,
      }),
    invalidate: (vars) =>
      vars.apply ? [projectServicesKeys.list(id), appKeys.all] : [],
  })
}

// ref: 2a1e0bfa9fa5

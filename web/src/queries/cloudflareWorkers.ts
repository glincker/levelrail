// Matches /api/v1/cloudflare/workers and /pages. Every wire shape of the Workers tab lives here.

import { useQuery } from '@tanstack/react-query'
import { ApiError } from '../lib/apiError'
import { cfRequest, hasCode, isCfUnavailable } from './cloudflareApi'
import type { StepUpNeed } from './cloudflareDnsEditor'
import { useApiMutation } from './useApiMutation'
import { cfCache } from './cloudflareQueryOptions'

export type WorkersSource = 'ok' | 'unavailable' | 'forbidden' | 'not_connected'
export type DeployKind = 'workers' | 'pages'
export type PagesEnv = 'production' | 'preview'

export interface WorkerRoute {
  id: string
  pattern: string
  zone_id: string
}

export interface WorkerDomain {
  id: string
  hostname: string
  zone_id: string
}

export interface Worker {
  name: string
  modified_at: string
  usage_model: string
  routes: WorkerRoute[]
  custom_domains: WorkerDomain[]
  latest: {
    id: string
    created_at: string
    author: string
    message: string
  } | null
}

export interface PagesLatest {
  id: string
  env: PagesEnv
  branch: string
  commit: string
  status: string
  created_at: string
  url: string
}

export interface PagesProject {
  name: string
  subdomain: string
  production_branch: string
  domains: string[]
  latest: PagesLatest | null
}

export interface WorkersList {
  workers: Worker[]
  pages: PagesProject[]
  // workers and pages split the old single verdict; cloudflare is ok only when both are.
  sources: {
    cloudflare: WorkersSource
    workers?: WorkersSource
    pages?: WorkersSource
  }
}

// Workers rows carry author and message, Pages rows carry branch and commit.
export interface Deployment {
  id: string
  created_at: string
  author?: string
  branch?: string
  message?: string
  commit?: string
  status?: string
  active: boolean
}

export interface DeploymentsList {
  deployments: Deployment[]
}

interface DeployRef {
  id: string
  created_at: string
}

export interface RollbackPlan {
  plan: { rollback: { target: string; from: DeployRef; to: DeployRef } }
  critical: boolean
  step_up: StepUpNeed
}

export interface RollbackInput {
  kind: DeployKind
  name: string
  deployment_id: string
  dry_run: boolean
}

export const workersKey = ['cloudflare', 'workers'] as const
const BASE = '/api/v1/cloudflare'
const one = (kind: DeployKind, name: string) =>
  `${BASE}/${kind}/${encodeURIComponent(name)}`

export const isWorkersUnavailable = isCfUnavailable
export const isMissingGrant = (e: unknown) => hasCode(e, 'missing_grant')
export const isNotProduction = (e: unknown) => hasCode(e, 'not_production')
export const isAlreadyActive = (e: unknown) => hasCode(e, 'already_active')
export const isDeploymentGone = (e: unknown) =>
  hasCode(e, 'deployment_not_found')
export const isServerError = (e: unknown) =>
  e instanceof ApiError && e.status >= 500

export function useWorkers() {
  return useQuery({
    ...cfCache('slow'),
    queryKey: workersKey,
    queryFn: ({ signal }) =>
      cfRequest<WorkersList>(`${BASE}/workers`, {
        signal,
        fallbackMessage: 'Could not load Workers and Pages',
      }),
    retry: false,
  })
}

export function useDeployments(kind: DeployKind, name: string, env: PagesEnv) {
  return useQuery({
    queryKey: [...workersKey, kind, name, 'deployments', env],
    queryFn: ({ signal }) =>
      cfRequest<DeploymentsList>(
        `${one(kind, name)}/deployments${kind === 'pages' ? `?env=${env}` : ''}`,
        { signal, fallbackMessage: 'Could not load deployments' },
      ),
    retry: false,
  })
}

export function rollbackRequest<T>(input: RollbackInput): Promise<T> {
  return cfRequest<T>(`${one(input.kind, input.name)}/rollback`, {
    method: 'POST',
    body: { deployment_id: input.deployment_id, dry_run: input.dry_run },
    fallbackMessage: 'Could not roll back the deployment',
  })
}

export function previewRollback(
  input: Omit<RollbackInput, 'dry_run'>,
): Promise<RollbackPlan> {
  return rollbackRequest<RollbackPlan>({ ...input, dry_run: true })
}

export function useRollback() {
  return useApiMutation<unknown, Omit<RollbackInput, 'dry_run'>>({
    meta: { errorToast: false },
    fn: (input) => rollbackRequest({ ...input, dry_run: false }),
    invalidate: [[...workersKey]],
  })
}

// ref: 6a106e4ef7ca

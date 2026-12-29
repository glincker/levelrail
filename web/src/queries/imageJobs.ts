// One-off jobs that run an image in a project, without an app
// (internal/api/image_jobs.go).

import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

export type ImageJobStatus =
  | 'starting'
  | 'running'
  | 'succeeded'
  | 'failed'
  | 'timed_out'
  | 'cancelled'
  | 'interrupted'

export interface ImageJob {
  id: string
  project_id: string
  environment_id?: string
  image: string
  image_ref: string
  command?: string
  command_withheld?: boolean
  env_names: string[]
  memory_limit_mb: number
  cpu_limit_millis: number
  timeout_seconds: number
  status: ImageJobStatus
  reason?: string
  exit_code?: number
  output?: string
  // Bytes of output dropped before `output`, because only the end is kept.
  output_start?: number
  output_withheld?: boolean
  created_by?: string
  created_at: string
  started_at?: string
  finished_at?: string
}

export interface StartImageJobInput {
  image: string
  command?: string[]
  environment_id?: string
  env?: Record<string, string>
  secrets?: Record<string, string>
  memory_limit_mb?: number
  cpu_limit_millis?: number
  timeout_seconds?: number
  registry_credential?: string
}

const DETAIL_POLL_MS = 1500
const LIST_POLL_MS = 5000

const imageJobKeys = {
  project: (projectId: string) => ['image-jobs', projectId] as const,
  list: (projectId: string) =>
    [...imageJobKeys.project(projectId), 'list'] as const,
  detail: (projectId: string, id: string) =>
    [...imageJobKeys.project(projectId), 'detail', id] as const,
}

const basePath = (projectId: string) =>
  `/api/v1/projects/${encodeURIComponent(projectId)}/image-jobs`

export function isImageJobActive(job: ImageJob): boolean {
  return job.status === 'starting' || job.status === 'running'
}

export function useImageJobs(projectId: string) {
  return useQuery({
    queryKey: imageJobKeys.list(projectId),
    queryFn: ({ signal }) =>
      apiRequest<ImageJob[]>(basePath(projectId), {
        fallbackMessage: 'fetch image jobs failed',
        signal,
      }),
    enabled: projectId !== '',
    refetchInterval: (query) =>
      query.state.data?.some(isImageJobActive) ? LIST_POLL_MS : false,
  })
}

export function useImageJob(projectId: string, id: string) {
  return useQuery({
    queryKey: imageJobKeys.detail(projectId, id),
    queryFn: ({ signal }) =>
      apiRequest<ImageJob>(`${basePath(projectId)}/${encodeURIComponent(id)}`, {
        fallbackMessage: 'fetch image job failed',
        signal,
      }),
    refetchInterval: (query) =>
      query.state.data && isImageJobActive(query.state.data)
        ? DETAIL_POLL_MS
        : false,
  })
}

export function useStartImageJob(projectId: string) {
  return useApiMutation<ImageJob, StartImageJobInput>({
    fn: (input) =>
      apiRequest<ImageJob>(basePath(projectId), {
        method: 'POST',
        body: input,
        fallbackMessage: 'start image job failed',
      }),
    invalidate: [imageJobKeys.list(projectId)],
    // The form shows the refusal next to the fields it is about.
    meta: { errorToast: false },
  })
}

export function useCancelImageJob(projectId: string, id: string) {
  return useApiMutation<ImageJob>({
    fn: () =>
      apiRequest<ImageJob>(
        `${basePath(projectId)}/${encodeURIComponent(id)}/cancel`,
        { method: 'POST', fallbackMessage: 'cancel image job failed' },
      ),
    invalidate: [imageJobKeys.project(projectId)],
    meta: { errorToast: false },
  })
}

// ref: 08357340ae7c

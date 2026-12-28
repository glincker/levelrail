// Per-project pipeline artifact limits (internal/api/pipeline_artifact_retention.go).
import { queryOptions, useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

export type ArtifactRetention = {
  project_id: string
  keep_runs: number
  keep_days: number
  // False means the global defaults apply, so the values shown are those defaults.
  own: boolean
}

export type ArtifactRetentionInput = Pick<
  ArtifactRetention,
  'keep_runs' | 'keep_days'
>

const url = (project: string) =>
  `/api/v1/projects/${encodeURIComponent(project)}/artifact-retention`

export const artifactRetentionKey = (project: string) =>
  ['artifact-retention', project] as const

async function fail(res: Response, what: string): Promise<never> {
  throw new ApiError(
    res.status,
    await readErrorMessage(res, `${what} failed: ${res.status}`),
  )
}

export const artifactRetentionQueryOptions = (project: string) =>
  queryOptions({
    queryKey: artifactRetentionKey(project),
    queryFn: async ({ signal }): Promise<ArtifactRetention> => {
      return apiRequest<ArtifactRetention>(url(project), {
        fallbackMessage: 'load artifact retention failed',
        signal,
      })
    },
  })

export function useArtifactRetention(project: string) {
  return useQuery(artifactRetentionQueryOptions(project))
}

export function useSaveArtifactRetention(project: string) {
  return useApiMutation<void, ArtifactRetentionInput>({
    meta: { errorToast: false },
    fn: async (body) => {
      const res = await fetch(url(project), {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(body),
      })
      if (!res.ok) return fail(res, 'save artifact retention')
    },
    invalidate: [artifactRetentionKey(project)],
  })
}

export function useClearArtifactRetention(project: string) {
  return useApiMutation<void, void>({
    meta: { errorToast: false },
    fn: async () => {
      const res = await fetch(url(project), { method: 'DELETE' })
      if (!res.ok) return fail(res, 'clear artifact retention')
    },
    invalidate: [artifactRetentionKey(project)],
  })
}

// ref: 89bad31f596c

// POST /api/v1/environments/{id}/env/copy (internal/api/environment_env_copy.go):
// values move server side, the response only names keys and actions.

import { ApiError, readErrorMessage } from '../lib/apiError'
import { environmentCompareKeys } from './environmentCompare'
import { useApiMutation } from './useApiMutation'

export type EnvCopyAction = 'add' | 'overwrite' | 'skip' | 'declared'

export interface EnvCopyResult {
  key: string
  action: EnvCopyAction
  secret: boolean
}

export interface EnvCopyResponse {
  from_environment_id: string
  environment_id: string
  dry_run: boolean
  results: EnvCopyResult[]
}

export interface EnvCopyRequest {
  from_environment_id: string
  keys: string[]
  overwrite: boolean
  dry_run: boolean
}

export async function copyEnvironmentEnv(
  toId: string,
  req: EnvCopyRequest,
): Promise<EnvCopyResponse> {
  const res = await fetch(
    `/api/v1/environments/${encodeURIComponent(toId)}/env/copy`,
    {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(req),
    },
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `copy environment env failed: ${res.status}`),
    )
  }
  return (await res.json()) as EnvCopyResponse
}

export function useCopyEnvironmentEnv(projectId: string, a: string, b: string) {
  return useApiMutation<EnvCopyResponse, { toId: string; req: EnvCopyRequest }>(
    {
      meta: { errorToast: false },
      fn: ({ toId, req }) => copyEnvironmentEnv(toId, req),
      invalidate: (_vars, res) =>
        res.dry_run ? [] : [environmentCompareKeys.compare(projectId, a, b)],
    },
  )
}

// ref: 40b82640c881

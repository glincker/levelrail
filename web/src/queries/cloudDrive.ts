import { ApiError, readErrorMessage } from '../lib/apiError'
import type { CloudProvider } from '../types/backupTarget'
import { backupTargetKeys } from './backupTargets'
import { useApiMutation } from './useApiMutation'

export interface CloudConnectRequest {
  provider: CloudProvider
  name: string
  folder?: string
  client_id: string
  client_secret?: string
  /** Reconnects this target instead of creating one. */
  target_id?: string
}

export interface CloudConnectStarted {
  session: string
  url: string
  user_code?: string
  paste_code: boolean
  expires_in: number
}

export interface CloudConnectStatus {
  status: 'pending' | 'connected'
}

async function post<T>(
  path: string,
  body: unknown,
  method = 'POST',
): Promise<T> {
  const res = await fetch(path, {
    method,
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `cloud sign-in failed: ${res.status}`),
    )
  }
  return (await res.json()) as T
}

export function useStartCloudConnect() {
  return useApiMutation({
    fn: (req: CloudConnectRequest) =>
      post<CloudConnectStarted>('/api/v1/backup-targets/cloud/connect', req),
    invalidate: [],
  })
}

export function useRenameCloudTarget() {
  return useApiMutation({
    fn: ({ id, name }: { id: string; name: string }) =>
      post<unknown>(
        `/api/v1/backup-targets/${encodeURIComponent(id)}`,
        { name },
        'PUT',
      ),
    invalidate: [backupTargetKeys.all],
  })
}

export function useFinishCloudConnect() {
  return useApiMutation({
    fn: ({ session, code }: { session: string; code?: string }) =>
      post<CloudConnectStatus>(
        `/api/v1/backup-targets/cloud/connect/${encodeURIComponent(session)}`,
        { code: code ?? '' },
      ),
    invalidate: (_vars, out) =>
      out.status === 'connected' ? [backupTargetKeys.all] : [],
  })
}

// ref: df3a4d4c09af

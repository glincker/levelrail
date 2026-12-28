import { useMutation, useQueryClient } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import type { CloudProvider } from '../types/backupTarget'
import { backupTargetKeys } from './backupTargets'

export interface CloudConnectRequest {
  provider: CloudProvider
  name: string
  folder?: string
  client_id: string
  client_secret?: string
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

async function post<T>(path: string, body: unknown): Promise<T> {
  const res = await fetch(path, {
    method: 'POST',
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
  return useMutation({
    mutationFn: (req: CloudConnectRequest) =>
      post<CloudConnectStarted>('/api/v1/backup-targets/cloud/connect', req),
  })
}

export function useFinishCloudConnect() {
  const client = useQueryClient()
  return useMutation({
    mutationFn: ({ session, code }: { session: string; code?: string }) =>
      post<CloudConnectStatus>(
        `/api/v1/backup-targets/cloud/connect/${encodeURIComponent(session)}`,
        { code: code ?? '' },
      ),
    onSuccess: (out) => {
      if (out.status === 'connected') {
        void client.invalidateQueries({ queryKey: backupTargetKeys.all })
      }
    },
  })
}

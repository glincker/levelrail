import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { useApiMutation } from './useApiMutation'

export type LoginGateAllow = 'app_viewers' | 'admins'

// Mirrors internal/api's appLoginGateResource.
export interface AppLoginGate {
  app: string
  enabled: boolean
  allow: LoginGateAllow
  inherited_from?: string
  domains: string[]
  warnings: string[]
  builtin_available: boolean
}

const key = (appName: string) => ['apps', appName, 'login-gate'] as const
const path = (appName: string) =>
  `/api/v1/apps/${encodeURIComponent(appName)}/login-gate`

async function request(
  appName: string,
  init?: RequestInit,
): Promise<AppLoginGate> {
  const res = await fetch(path(appName), init)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `login gate failed: ${res.status}`),
    )
  }
  return (await res.json()) as AppLoginGate
}

export function useAppLoginGate(appName: string) {
  return useQuery({
    queryKey: key(appName),
    queryFn: () => request(appName),
    staleTime: 30_000,
  })
}

export function useSetAppLoginGate(appName: string) {
  return useApiMutation({
    fn: (body: { enabled: boolean; allow: LoginGateAllow }) =>
      request(appName, {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(body),
      }),
    invalidate: [key(appName)],
  })
}

// ref: b67877a68308

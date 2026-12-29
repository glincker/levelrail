import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

export type LoginGateAllow = 'app_viewers' | 'admins'

// Mirrors internal/api's appLoginGateResource.
export interface AppLoginGate {
  app: string
  enabled: boolean
  allow: LoginGateAllow
  // An install keeps the app closed until its first administrator exists.
  setup_hold?: boolean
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
  url = path(appName),
): Promise<AppLoginGate> {
  const res = await fetch(url, init)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `login gate failed: ${res.status}`),
    )
  }
  return (await res.json()) as AppLoginGate
}

export function useAppLoginGate(appName: string, enabled = true) {
  return useQuery({
    enabled,
    queryKey: key(appName),
    queryFn: ({ signal }) => request(appName, { signal: readSignal(signal) }),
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

export function useReleaseSetupHold(appName: string) {
  return useApiMutation({
    fn: () =>
      request(
        appName,
        { method: 'POST' },
        `/api/v1/apps/${encodeURIComponent(appName)}/setup-hold/release`,
      ),
    invalidate: [key(appName)],
  })
}

// ref: b67877a68308

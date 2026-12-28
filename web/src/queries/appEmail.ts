// Fetchers and mutation hooks for /api/v1/apps/{name}/email
// (internal/api/apps_email.go).

import { useQuery } from '@tanstack/react-query'
import { requestJson, requestVoid } from './models'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

export interface AppEmail {
  attached: boolean
  provider_id?: string
  provider_name?: string
  backend?: string
  from?: string
  env_vars: string[]
  overrides_shared?: string[]
  created_at?: string
}

export const appEmailKeys = {
  detail: (appName: string) => ['appEmail', appName] as const,
}

const appEmailUrl = (appName: string) =>
  `/api/v1/apps/${encodeURIComponent(appName)}/email`

const jsonBody = (method: string, body: unknown): RequestInit => ({
  method,
  headers: { 'Content-Type': 'application/json' },
  body: JSON.stringify(body),
})

export function useAppEmail(appName: string) {
  return useQuery({
    queryKey: appEmailKeys.detail(appName),
    queryFn: ({ signal }) =>
      requestJson<AppEmail>(
        appEmailUrl(appName),
        { signal: readSignal(signal) },
        'fetch app email',
      ),
    enabled: appName.length > 0,
  })
}

export function useAttachAppEmail(appName: string) {
  return useApiMutation({
    fn: (input: { providerId: string; from?: string }) =>
      requestJson<AppEmail>(
        appEmailUrl(appName),
        jsonBody('PUT', {
          provider_id: input.providerId,
          from: input.from,
        }),
        'attach email provider',
      ),
    invalidate: [appEmailKeys.detail(appName)],
  })
}

export function useDetachAppEmail(appName: string) {
  return useApiMutation({
    fn: () =>
      requestVoid(
        appEmailUrl(appName),
        { method: 'DELETE' },
        'detach email provider',
      ),
    invalidate: [appEmailKeys.detail(appName)],
  })
}

export function useTestAppEmail(appName: string) {
  return useApiMutation({
    fn: (to: string) =>
      requestJson<{ to: string }>(
        `${appEmailUrl(appName)}/test`,
        jsonBody('POST', { to: to || undefined }),
        'send test email',
      ),
    invalidate: [],
  })
}

// ref: 4b52b9d70462

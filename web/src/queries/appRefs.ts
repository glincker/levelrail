// GET /api/v1/apps/{name}/env/app-refs (internal/api/env_app_refs.go); adding uses the plain env merge.
import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { appKeys } from './apps'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

export interface AppRefs {
  targets: { app: string; url?: string; internal_url?: string }[]
  refs: {
    key: string
    app: string
    field: string
    value?: string
    error?: string
  }[]
}

const appPath = (app: string) => `/api/v1/apps/${encodeURIComponent(app)}`
const refsKey = (app: string) => ['app-refs', app] as const

async function send(url: string, init?: RequestInit) {
  const res = await fetch(url, init)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `request failed: ${String(res.status)}`),
    )
  }
  return res
}

export function useAppRefs(app: string) {
  return useQuery({
    queryKey: refsKey(app),
    retry: false,
    queryFn: async ({ signal }) => {
      const res = await send(`${appPath(app)}/env/app-refs`, {
        signal: readSignal(signal),
      })
      return (await res.json()) as AppRefs
    },
  })
}

export function useAddAppRef(app: string) {
  return useApiMutation<void, { key: string; token: string }>({
    meta: { errorToast: false },
    invalidate: [refsKey(app), appKeys.detail(app)],
    fn: async ({ key, token }) => {
      await send(`${appPath(app)}/env`, {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ set: { [key]: token } }),
      })
    },
  })
}

// ref: f321870e0135

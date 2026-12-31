// POST /api/v1/apps/{name}/env/code-scan (internal/api/env_code_scan.go) and the one click fixes.
import type { EnvWarning } from './appPreviewEnv'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { appKeys } from './apps'
import { useApiMutation } from './useApiMutation'

export interface EnvCodeScan {
  commit: string
  files: number
  truncated: boolean
  missing: { key: string; file: string; line: number; secret: boolean }[]
  unused: { key: string; kind: 'plain' | 'secret' | 'database' | 'vault' }[]
  inherited?: {
    key: string
    source: 'organization' | 'project' | 'environment'
  }[]
}

export type EnvCodeFix =
  | { action: 'add'; key: string; value: string; secret: boolean }
  | { action: 'remove'; key: string; secret: boolean }

const appPath = (app: string) => `/api/v1/apps/${encodeURIComponent(app)}`

async function send(url: string, method: string, body?: unknown) {
  const res = await fetch(url, {
    method,
    headers: body ? { 'Content-Type': 'application/json' } : undefined,
    body: body ? JSON.stringify(body) : undefined,
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `request failed: ${String(res.status)}`),
    )
  }
  return res
}

export function useScanEnvCode(app: string) {
  return useApiMutation<EnvCodeScan, void>({
    meta: { errorToast: false },
    invalidate: [],
    fn: async () => {
      const res = await send(`${appPath(app)}/env/code-scan`, 'POST')
      return (await res.json()) as EnvCodeScan
    },
  })
}

export function useFixEnvCode(app: string) {
  return useApiMutation<EnvWarning[] | undefined, EnvCodeFix>({
    // A secret value must not linger in the mutation cache.
    gcTime: 0,
    invalidate: [appKeys.detail(app)],
    fn: async (fix) => {
      const secretURL = `${appPath(app)}/secrets/${encodeURIComponent(fix.key)}`
      if (fix.action === 'add') {
        const res = await (fix.secret
          ? send(secretURL, 'PUT', { value: fix.value })
          : send(`${appPath(app)}/env`, 'PUT', {
              set: { [fix.key]: fix.value },
            }))
        if (res.status === 204) return undefined
        const body = (await res.json().catch(() => null)) as {
          warnings?: EnvWarning[]
        } | null
        return body?.warnings
      } else {
        await (fix.secret
          ? send(secretURL, 'DELETE')
          : send(`${appPath(app)}/env`, 'PUT', { unset: [fix.key] }))
        return undefined
      }
    },
  })
}

// ref: 914d8a5360a5

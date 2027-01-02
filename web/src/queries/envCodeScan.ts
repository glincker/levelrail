// POST /api/v1/apps/{name}/env/code-scan (internal/api/env_code_scan.go) and the one click fixes.
import type { EnvWarning } from './appPreviewEnv'
import { apiRequest } from '../lib/apiRequest'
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

const send = <T>(url: string, method: string, body?: unknown) =>
  apiRequest<T>(url, { method, body, fallbackMessage: 'request failed' })

export function useScanEnvCode(app: string) {
  return useApiMutation<EnvCodeScan, void>({
    meta: { errorToast: false },
    invalidate: [],
    fn: () => send<EnvCodeScan>(`${appPath(app)}/env/code-scan`, 'POST'),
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
        type Reply = { warnings?: EnvWarning[] } | null
        const reply = await (fix.secret
          ? send<Reply>(secretURL, 'PUT', { value: fix.value })
          : send<Reply>(`${appPath(app)}/env`, 'PUT', {
              set: { [fix.key]: fix.value },
            }))
        return reply?.warnings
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

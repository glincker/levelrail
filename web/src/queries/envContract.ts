import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

export type EnvContractMode = 'off' | 'warn' | 'block'
export type EnvContractViolationKind =
  'missing' | 'empty' | 'malformed' | 'not_secret_but_sensitive'

export interface EnvContractRule {
  key: string
  required: boolean
  format: string
  secret: boolean
  source: string
}

export interface EnvContractViolation {
  key: string
  kind: EnvContractViolationKind
  reason: string
}

export interface EnvContract {
  rules: EnvContractRule[]
  mode: EnvContractMode
}

export interface EnvContractCheck {
  violations: EnvContractViolation[]
  mode: EnvContractMode
}

export const envContractKeys = {
  all: (app: string) => ['envContract', app] as const,
  rules: (app: string) => ['envContract', app, 'rules'] as const,
  check: (app: string, signature: string) =>
    ['envContract', app, 'check', signature] as const,
}

const path = (app: string) =>
  `/api/v1/apps/${encodeURIComponent(app)}/env/contract`

async function readJSON<T>(res: Response, what: string): Promise<T> {
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${what} failed: ${String(res.status)}`),
    )
  }
  return (await res.json()) as T
}

export function useEnvContract(app: string) {
  return useQuery({
    queryKey: envContractKeys.rules(app),
    queryFn: async ({ signal }): Promise<EnvContract> => {
      const body = await readJSON<{
        rules: EnvContractRule[] | null
        mode: EnvContractMode
      }>(
        await fetch(path(app), { signal: readSignal(signal) }),
        'load env contract',
      )
      return { rules: body.rules ?? [], mode: body.mode }
    },
  })
}

// The signature changes when the app env changes, so violations refetch.
export function useEnvContractCheck(app: string, signature: string) {
  return useQuery({
    queryKey: envContractKeys.check(app, signature),
    queryFn: async (): Promise<EnvContractCheck> => {
      const body = await readJSON<{
        violations: EnvContractViolation[] | null
        mode: EnvContractMode
      }>(await fetch(`${path(app)}/check`, { method: 'POST' }), 'check env')
      return { violations: body.violations ?? [], mode: body.mode }
    },
  })
}

export function useSaveEnvContract(app: string) {
  return useApiMutation({
    meta: { errorToast: false },
    fn: async (rules: EnvContractRule[]) => {
      const res = await fetch(path(app), {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ rules }),
      })
      return readJSON<{ rules: EnvContractRule[] | null }>(
        res,
        'save env contract',
      )
    },
    invalidate: [envContractKeys.all(app)],
  })
}

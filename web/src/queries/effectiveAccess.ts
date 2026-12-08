import { queryOptions } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'

export type EffectiveSubjectKind = 'user' | 'token'

export interface EffectiveDenial {
  ability: string
  reason: string
}

export interface EffectiveApp {
  name: string
  abilities: string[]
  denied: EffectiveDenial[]
}

export interface EffectiveProject {
  id: string
  name: string
  team_id: string
  role: string
  abilities: string[]
  why: string
  apps: EffectiveApp[]
}

export interface EffectiveAccess {
  subject: { kind: string; id: string; name: string; revoked?: boolean }
  projects: EffectiveProject[]
}

export const effectiveAccessKeys = {
  subject: (kind: EffectiveSubjectKind, id: string) =>
    ['access', 'effective', kind, id] as const,
}

// GET /api/v1/access/effective answers 403 to callers who may not inspect the subject.
export function effectiveAccessQueryOptions(
  kind: EffectiveSubjectKind,
  id: string,
  enabled: boolean,
) {
  return queryOptions({
    queryKey: effectiveAccessKeys.subject(kind, id),
    enabled,
    retry: false,
    queryFn: async (): Promise<EffectiveAccess> => {
      const res = await fetch(
        `/api/v1/access/effective?${kind}=${encodeURIComponent(id)}`,
      )
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `fetch access failed: ${res.status}`),
        )
      }
      return (await res.json()) as EffectiveAccess
    },
  })
}

// ref: 2be757eff080

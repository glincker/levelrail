// GET /api/v1/projects/{id}/environments/settings-diff, and the health copy it
// plans, written through PUT /api/v1/apps/{name}/health with If-Match.

import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { useApiMutation } from './useApiMutation'

export interface SettingsDiffItem {
  field: string
  group: 'look' | 'expected'
  a: string
  b: string
}

export interface HealthCopyPlan {
  source_app: string
  target_app: string
  allowed: boolean
  reason_code?: string
  reason?: string
  before: unknown
  after: unknown
  target_revision: string
  plan: string
  port_differs: boolean
}

export interface SettingsDiffApp {
  key: string
  app_a?: string
  app_b?: string
  status: 'paired' | 'missing_in_a' | 'missing_in_b' | 'cannot_pair'
  items: SettingsDiffItem[]
  health_copy?: HealthCopyPlan
}

export interface SettingsDiff {
  a: { id: string; name: string; protected: boolean }
  b: { id: string; name: string; protected: boolean }
  apps: SettingsDiffApp[]
  look: number
}

const settingsDiffKey = (projectId: string, a: string, b: string) =>
  ['environments', 'settings-diff', projectId, a, b] as const

export function useSettingsDiff(projectId: string, a: string, b: string) {
  return useQuery({
    queryKey: settingsDiffKey(projectId, a, b),
    queryFn: async (): Promise<SettingsDiff> => {
      const params = new URLSearchParams({ a, b })
      const res = await fetch(
        `/api/v1/projects/${encodeURIComponent(projectId)}/environments/settings-diff?${params.toString()}`,
      )
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `compare settings failed: ${res.status}`),
        )
      }
      return (await res.json()) as SettingsDiff
    },
  })
}

export function useCopyHealth() {
  return useApiMutation<void, HealthCopyPlan, ApiError>({
    fn: async (plan) => {
      const res = await fetch(
        `/api/v1/apps/${encodeURIComponent(plan.target_app)}/health`,
        {
          method: 'PUT',
          headers: {
            'Content-Type': 'application/json',
            'If-Match': `"${plan.target_revision}"`,
          },
          body: JSON.stringify(plan.after),
        },
      )
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(
            res,
            `copy health check failed: ${res.status}`,
          ),
        )
      }
    },
    // A 409 means the plan on screen is stale, so it is read again too.
    invalidate: [['environments', 'settings-diff']],
    invalidateOnError: [['environments', 'settings-diff']],
  })
}

// ref: 6f6d7048ae36

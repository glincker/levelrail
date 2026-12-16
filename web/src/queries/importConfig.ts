// POST /api/v1/imports/config/plan (internal/api/imports_config.go): turns an
// uploaded Procfile and app.json into stack documents. It creates nothing.

import { ApiError, readErrorMessage } from '../lib/apiError'
import type { IacFile } from './iac'
import { useApiMutation } from './useApiMutation'

export interface ImportConfigRequest {
  files: Record<string, string>
  stack?: string
  image_repo?: string
}

export interface ImportConfigFinding {
  code: string
  severity: 'blocker' | 'warn' | 'info'
  source: string
  subject?: string
  message: string
  fix: string
}

export interface ImportConfigPlan {
  detected: string[]
  services: string[]
  findings: ImportConfigFinding[]
  stack: string
  files: IacFile[]
}

// Nothing is created, so there is nothing to invalidate.
export function useImportConfigPlan() {
  return useApiMutation<ImportConfigPlan, ImportConfigRequest>({
    meta: { errorToast: false },
    invalidate: [],
    fn: async (req) => {
      const res = await fetch('/api/v1/imports/config/plan', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(req),
      })
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, 'config plan failed'),
        )
      }
      return (await res.json()) as ImportConfigPlan
    },
  })
}

// ref: e23fe72800d9

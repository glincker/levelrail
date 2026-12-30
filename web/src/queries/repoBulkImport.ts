// Plan or create one app per repository: POST /api/v1/imports/repos/bulk.
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

// Server cap on one request.
export const REPO_BULK_MAX = 20

export interface RepoBulkEntry {
  repo_url: string
  branch: string
  name?: string
  port?: number
}

export interface RepoBulkResult {
  repo_url: string
  branch: string
  name?: string
  renamed?: boolean
  build_type?: string
  port?: number
  status: 'would_create' | 'created' | 'failed'
  message?: string
}

export function useRepoBulkImport() {
  return useApiMutation({
    meta: { errorToast: false },
    fn: (body: { repos: RepoBulkEntry[]; dry_run: boolean; deploy: boolean }) =>
      apiRequest<{ dry_run: boolean; results: RepoBulkResult[] }>(
        '/api/v1/imports/repos/bulk',
        { method: 'POST', body, fallbackMessage: 'import repositories failed' },
      ),
    invalidate: (vars) => (vars.dry_run ? [] : [['apps']]),
  })
}

// ref: 34968284a100

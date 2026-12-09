import { ApiError, readErrorMessage } from '../lib/apiError'
import type { MigrationFinding } from '../lib/migrationFindings'
import { useApiMutation } from './useApiMutation'

export interface MigrationLintResult {
  dialect: string
  findings: MigrationFinding[] | null
  truncated: boolean
  mode: string
}

export function useLintMigration() {
  return useApiMutation({
    invalidate: [],
    fn: async (body: { sql: string; dialect: string }) => {
      const res = await fetch('/api/v1/database-migrations/lint', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(body),
      })
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `check migration failed: ${res.status}`),
        )
      }
      return (await res.json()) as MigrationLintResult
    },
  })
}

// ref: 8a1ef93d4396

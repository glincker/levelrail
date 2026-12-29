import { apiRequest } from '../lib/apiRequest'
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
      return apiRequest<MigrationLintResult>(
        '/api/v1/database-migrations/lint',
        { method: 'POST', body, fallbackMessage: 'check migration failed' },
      )
    },
  })
}

// ref: 8a1ef93d4396

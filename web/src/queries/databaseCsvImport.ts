import { ApiError, readErrorMessage } from '../lib/apiError'
import { useInvalidatingMutation } from '../lib/useInvalidatingMutation'
import { databaseViewerKeys } from './databaseViewer'

export interface CsvImportOptions {
  csv: string
  delimiter: string
  no_header: boolean
  empty_text: boolean
  /** File column to table column, '' skips it. Left out, equal names are matched. */
  columns?: Record<string, string>
}

export interface CsvImportResult {
  applied: boolean
  file_columns: string[]
  table_columns: string[]
  columns: Record<string, string>
  rows: number
  sample?: string[][]
  inserted?: number
}

interface CsvImportInput {
  options: CsvImportOptions
  dryRun: boolean
}

export function useCsvImport(name: string, schema: string, table: string) {
  return useInvalidatingMutation({
    meta: { errorToast: false },
    mutationFn: async ({ options, dryRun }: CsvImportInput) => {
      const res = await fetch(
        `/api/v1/databases/${encodeURIComponent(name)}/tables/${encodeURIComponent(schema)}/${encodeURIComponent(table)}/rows/import`,
        {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(
            dryRun
              ? { ...options, dry_run: true }
              : { ...options, confirm: name },
          ),
        },
      )
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, 'csv import'),
        )
      }
      return (await res.json()) as CsvImportResult
    },
    invalidate: (_data, { dryRun }) =>
      dryRun ? [] : [[...databaseViewerKeys.all(name), 'page']],
  })
}

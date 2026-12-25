import { ApiError, readErrorMessage } from '../lib/apiError'
import { useInvalidatingMutation } from '../lib/useInvalidatingMutation'
import type { DbCell } from '../types/databaseViewer'
import { databaseViewerKeys } from './databaseViewer'

/** One pending edit; original is the full row as shown, values the new cells. */
export interface RowChange {
  op: 'update' | 'insert' | 'delete'
  original?: Record<string, DbCell>
  values?: Record<string, DbCell>
}

/** What the explorer keeps for one table until the page is left. */
export interface RowEditState {
  pending: RowChange[]
  undo: RowChange[]
}

export interface RowEditResult {
  applied: boolean
  statements: string[]
  updated: number
  inserted: number
  deleted: number
  referenced_by?: string
  /** A row to delete holds binary data, so there will be no undo. */
  no_undo?: boolean
  undo?: RowChange[]
}

interface RowEditInput {
  changes: RowChange[]
  dryRun: boolean
}

export function useRowEdit(name: string, schema: string, table: string) {
  return useInvalidatingMutation({
    meta: { errorToast: false },
    mutationFn: async ({ changes, dryRun }: RowEditInput) => {
      const res = await fetch(
        `/api/v1/databases/${encodeURIComponent(name)}/tables/${encodeURIComponent(schema)}/${encodeURIComponent(table)}/rows/edit`,
        {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(
            dryRun ? { changes, dry_run: true } : { changes, confirm: name },
          ),
        },
      )
      if (!res.ok) {
        throw new ApiError(res.status, await readErrorMessage(res, 'row edit'))
      }
      return (await res.json()) as RowEditResult
    },
    invalidate: (_data, { dryRun }) =>
      dryRun ? [] : [[...databaseViewerKeys.all(name), 'page']],
  })
}

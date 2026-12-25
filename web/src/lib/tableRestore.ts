// Logic for restoring one table of a backup, mirroring `levelrail-cli backups restore-table`.
import { ApiError } from './apiError'
import type { DbSchemaResponse } from '../types/databaseViewer'

export interface TableRestoreRequest {
  backup_id: string
  schema: string
  table: string
  new_table?: string
  dry_run?: boolean
  plan_hash?: string
  confirm?: string
}

export interface TableRestorePlan {
  database_name: string
  backup_id: string
  backup_taken_at: string
  schema: string
  table: string
  new_table: string
  table_exists: boolean
  estimated_rows?: number
  scratch_bytes: number
  not_copied: string[] | null
  plan_hash: string
}

export interface TableRestoreRun {
  id: string
  database_name: string
  backup_id: string
  schema: string
  table: string
  new_table: string
  status: 'running' | 'succeeded' | 'failed'
  rows?: number
  error?: string
  started_at: string
  finished_at?: string
}

const DEFAULT_SCHEMA = 'public'
// Where Postgres silently cuts a name, in bytes.
const MAX_NAME_BYTES = 63

/** Splits "[schema.]table" at the first dot, as the CLI does. */
export function parseTableName(input: string): {
  schema: string
  table: string
} {
  const dot = input.indexOf('.')
  if (dot < 0) return { schema: DEFAULT_SCHEMA, table: input }
  return { schema: input.slice(0, dot), table: input.slice(dot + 1) }
}

function usableName(name: string): boolean {
  return (
    name !== '' &&
    new TextEncoder().encode(name).length <= MAX_NAME_BYTES &&
    !/[\\\p{Cc}]/u.test(name)
  )
}

export type TableNameProblem = 'name' | 'system' | 'same'

/** The server's name refusals, checked before the request. newTable may be empty. */
export function tableNameProblem(
  input: string,
  newTable: string,
): TableNameProblem | null {
  const { schema, table } = parseTableName(input)
  if (!usableName(schema) || !usableName(table)) return 'name'
  if (newTable !== '' && !usableName(newTable)) return 'name'
  if (schema.startsWith('pg_') || schema === 'information_schema') {
    return 'system'
  }
  return newTable === table ? 'same' : null
}

export function tableOptions(schema: DbSchemaResponse | undefined): string[] {
  return (schema?.schemas ?? []).flatMap((s) =>
    (s.tables ?? [])
      .filter((tb) => !tb.kind?.includes('view'))
      .map((tb) => `${s.name}.${tb.name}`),
  )
}

/** True when the answer does not say whether the server started the run. */
export function isUnclearStart(error: unknown): boolean {
  if (!(error instanceof ApiError)) return true
  return error.status >= 500 && error.status !== 501 && error.status !== 507
}

export type StartOutcome =
  { kind: 'run'; run: TableRestoreRun } | { kind: 'unclear'; message: string }

/**
 * Starts a reviewed restore. A definite refusal throws; an unclear answer reads
 * the runs again and never sends the start twice.
 */
export async function startTableRestoreChecked(
  req: TableRestoreRequest,
  api: {
    start: (req: TableRestoreRequest) => Promise<TableRestoreRun>
    list: () => Promise<TableRestoreRun[]>
  },
): Promise<StartOutcome> {
  const known = await api.list().then(
    (rows) => new Set(rows.map((r) => r.id)),
    () => null,
  )
  try {
    return { kind: 'run', run: await api.start(req) }
  } catch (error) {
    if (!isUnclearStart(error)) throw error
    const rows = await api.list().catch(() => [])
    const run = rows.find(
      (r) =>
        r.backup_id === req.backup_id &&
        r.schema === req.schema &&
        r.table === req.table &&
        r.new_table === req.new_table &&
        // Without an earlier list only a running row is surely this attempt.
        (known ? !known.has(r.id) : r.status === 'running'),
    )
    if (run) return { kind: 'run', run }
    return {
      kind: 'unclear',
      message: error instanceof Error ? error.message : String(error),
    }
  }
}

// ref: 66429eac9f42

import { describe, expect, it, vi } from 'vitest'
import { ApiError } from './apiError'
import {
  parseTableName,
  startTableRestoreChecked,
  tableNameProblem,
  type TableRestoreRun,
} from './tableRestore'

const req = {
  backup_id: 'b1',
  schema: 'public',
  table: 'orders',
  new_table: 'orders_copy',
}
const run: TableRestoreRun = {
  ...req,
  id: 'tbr_1',
  database_name: 'shop',
  status: 'running',
  started_at: '2026-09-01T10:00:00Z',
}

describe('table names', () => {
  it('splits at the first dot and defaults to public', () => {
    expect(parseTableName('orders')).toEqual({
      schema: 'public',
      table: 'orders',
    })
    expect(parseTableName('a.b.c')).toEqual({ schema: 'a', table: 'b.c' })
  })

  it('refuses what the server refuses', () => {
    expect(tableNameProblem('orders', '')).toBeNull()
    expect(tableNameProblem('public.', '')).toBe('name')
    expect(tableNameProblem('a\\b', '')).toBe('name')
    expect(tableNameProblem('x'.repeat(64), '')).toBe('name')
    expect(tableNameProblem('pg_catalog.x', '')).toBe('system')
    expect(tableNameProblem('orders', 'orders')).toBe('same')
  })
})

describe('startTableRestoreChecked', () => {
  it('throws a definite refusal without reading the runs again', async () => {
    const list = vi.fn().mockResolvedValue([])
    const start = vi.fn().mockRejectedValue(new ApiError(409, 'busy'))
    await expect(
      startTableRestoreChecked(req, { start, list }),
    ).rejects.toThrow('busy')
    expect(list).toHaveBeenCalledTimes(1)
  })

  it('follows the new run after a lost answer and starts once', async () => {
    const list = vi.fn().mockResolvedValueOnce([]).mockResolvedValue([run])
    const start = vi.fn().mockRejectedValue(new TypeError('network'))
    await expect(
      startTableRestoreChecked(req, { start, list }),
    ).resolves.toEqual({ kind: 'run', run })
    expect(start).toHaveBeenCalledTimes(1)
  })

  it('stays unclear when only an older run matches', async () => {
    const list = vi.fn().mockResolvedValue([run])
    const start = vi.fn().mockRejectedValue(new ApiError(502, 'gateway'))
    await expect(
      startTableRestoreChecked(req, { start, list }),
    ).resolves.toEqual({ kind: 'unclear', message: 'gateway' })
  })
})

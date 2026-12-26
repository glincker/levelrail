import { screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import type { TFunction } from 'i18next'
import '../../i18n'
import { renderWithQuery } from '../../test/renderWithQuery'
import { RestoreTestRow } from './RestoreTestRow'
import { restoreTestSummary } from './restoreTestSummary'
import type { BackupDrill } from '../../types/backupProtection'

vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ can: () => true }),
}))

const base = {
  id: 'bkd_1',
  backup_id: 'bkh_1',
  resource_kind: 'database',
  trigger: 'manual',
  bytes: 0,
  duration_ms: 4200,
  started_at: '2026-10-01T00:00:00Z',
  finished_at: '2026-10-01T00:00:04Z',
} as unknown as BackupDrill

const t = ((key: string) => key) as unknown as TFunction<'backups'>

describe('RestoreTestRow', () => {
  it('shows the off-server step when the newest backup is local', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL) => {
        const url = input instanceof Request ? input.url : String(input)
        const body = url.includes('backup-targets')
          ? [{ id: 't1', provider: 'local', endpoint: 'local://' }]
          : url.includes('/backups')
            ? [{ id: 'b1', target_id: 't1', status: 'succeeded' }]
            : []
        return Promise.resolve(new Response(JSON.stringify(body)))
      }),
    )
    renderWithQuery(<RestoreTestRow databaseName="pg" />)
    expect(
      await screen.findByRole('button', { name: 'Add off-server target' }),
    ).toBeTruthy()
    expect(screen.queryByRole('button', { name: /restore test/i })).toBeNull()
    vi.unstubAllGlobals()
  })

  it('offers Retry, not a test, when backup history fails to load', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL) => {
        const url = input instanceof Request ? input.url : String(input)
        const failed = url.includes('/backups') && !url.includes('drills')
        return Promise.resolve(
          new Response(failed ? '{"error":"boom"}' : '[]', {
            status: failed ? 500 : 200,
          }),
        )
      }),
    )
    renderWithQuery(<RestoreTestRow databaseName="pg" />)
    expect(
      await screen.findByRole('button', { name: 'Retry' }),
    ).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /restore test/i })).toBeNull()
    vi.unstubAllGlobals()
  })
})

describe('restoreTestSummary', () => {
  it('reports never run', () => {
    expect(restoreTestSummary(t, undefined)).toBe('restoreTest.neverRun')
  })
  it('reports ok', () => {
    const done = { ...base, status: 'passed' as const, content_ok: true }
    expect(restoreTestSummary(t, done)).toBe('restoreTest.ok')
    expect(restoreTestSummary(t, { ...done, content_ok: false })).toBe(
      'restoreTest.unverified',
    )
  })
  it('reports failed and running', () => {
    expect(restoreTestSummary(t, { ...base, status: 'failed' })).toBe(
      'restoreTest.failed',
    )
    expect(restoreTestSummary(t, { ...base, status: 'canceled' })).toBe(
      'restoreTest.canceled',
    )
    expect(restoreTestSummary(t, { ...base, status: 'running' })).toBe(
      'restoreTest.running',
    )
  })
})

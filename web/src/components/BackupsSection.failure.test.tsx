import { screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { BackupHistoryTableView } from './BackupsSection'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import type { BackupHistoryRecord } from '../types/backupHistory'

describe('backup history failure guidance', () => {
  it('shows the server fix under a failed backup', () => {
    const record: BackupHistoryRecord = {
      id: 'b1',
      resource_kind: 'database',
      target_id: 'tgt_1',
      status: 'failed',
      error: 'pg_dump exited with status 1',
      failure_kind: 'other',
      guidance: 'Check that the database is running.',
      started_at: '2026-09-01T10:00:00Z',
    }
    renderWithQueryI18n(
      <BackupHistoryTableView
        isLoading={false}
        error={null}
        history={[record]}
        emptyMessage="none"
        exhausted
        loadingMore={false}
        loadMoreError={null}
        onLoadMore={() => undefined}
        targetName={() => 'bucket'}
        renderVerification={() => null}
        renderActions={() => null}
        renderDeleteAction={() => null}
        renderRetry={() => null}
      />,
    )
    expect(
      screen.getAllByText('Check that the database is running.').length,
    ).toBeGreaterThan(0)
  })
})

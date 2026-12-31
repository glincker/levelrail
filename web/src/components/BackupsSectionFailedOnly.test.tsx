import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { BackupHistoryTableView } from './BackupsSection'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import type { BackupHistoryRecord } from '../types/backupHistory'

function record(
  id: string,
  status: BackupHistoryRecord['status'],
): BackupHistoryRecord {
  return {
    id,
    resource_kind: 'database',
    target_id: 'tgt_1',
    status,
    started_at: '2026-09-01T10:00:00Z',
  }
}

function renderTable(history: BackupHistoryRecord[]) {
  renderWithQueryI18n(
    <BackupHistoryTableView
      isLoading={false}
      error={null}
      history={history}
      emptyMessage="none"
      exhausted={false}
      loadingMore={false}
      loadMoreError={null}
      onLoadMore={vi.fn()}
      targetName={() => 'bucket'}
      renderVerification={() => null}
      renderActions={() => null}
      renderDeleteAction={() => null}
      renderRetry={() => <button type="button">retry-newest</button>}
    />,
  )
}

describe('backup history failed only toggle', () => {
  it('is hidden when nothing failed', () => {
    renderTable([record('a', 'succeeded')])
    expect(screen.queryByRole('button', { name: /Failed only/ })).toBeNull()
  })

  it('keeps Load older and never offers retry on an older failure', async () => {
    const user = userEvent.setup()
    renderTable([record('b', 'succeeded'), record('a', 'failed')])

    const toggle = screen.getByRole('button', { name: 'Failed only (1)' })
    await user.click(toggle)

    expect(toggle).toHaveAttribute('aria-pressed', 'true')
    expect(screen.queryByRole('button', { name: 'retry-newest' })).toBeNull()
    expect(
      screen.getByRole('button', { name: 'Load older backups' }),
    ).toBeInTheDocument()
  })
})

import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { BackupHistoryTableView, RetryBackupButton } from './BackupsSection'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import type { UseMutationResult } from '@tanstack/react-query'
import type { ApiError } from '../lib/apiError'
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

function renderTable(history: BackupHistoryRecord[], mutate = vi.fn()) {
  const trigger = {
    mutate,
    isPending: false,
  } as unknown as UseMutationResult<unknown, ApiError, string>
  renderWithQueryI18n(
    <BackupHistoryTableView
      isLoading={false}
      error={null}
      history={history}
      emptyMessage="none"
      exhausted
      loadingMore={false}
      loadMoreError={null}
      onLoadMore={() => undefined}
      targetName={() => 'bucket'}
      renderVerification={() => null}
      renderActions={() => null}
      renderDeleteAction={() => null}
      renderRetry={(r) => (
        <RetryBackupButton targetId={r.target_id} trigger={trigger} />
      )}
    />,
  )
  return mutate
}

describe('backup history retry', () => {
  it('retries the newest failed record on the same target', async () => {
    const user = userEvent.setup()
    const mutate = renderTable([record('b', 'failed'), record('a', 'failed')])

    const buttons = screen.getAllByRole('button', { name: 'Try again' })
    await user.click(buttons[0] as HTMLElement)

    expect(mutate).toHaveBeenCalledWith('tgt_1', expect.anything())
  })

  it('offers nothing when the newest record did not fail', () => {
    renderTable([record('b', 'succeeded'), record('a', 'failed')])
    expect(screen.queryByRole('button', { name: 'Try again' })).toBeNull()
  })
})

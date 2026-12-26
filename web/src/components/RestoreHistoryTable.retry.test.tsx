import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { RestoreHistoryTableView } from './RestoreHistoryTable'
import type { BackupHistoryRecord } from '../types/backupHistory'
import type { RestoreHistoryRecord } from '../types/restoreHistory'

vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (k: string) => k }),
}))
vi.mock('./RestoreStatusCell', () => ({ RestoreStatusCell: () => null }))
vi.mock('./BackupSourceRef', () => ({ BackupSourceRef: () => null }))
vi.mock('./RestoreBackupDialog', () => ({ RestoreBackupDialog: () => null }))

const backup = { id: 'bkh_1', status: 'succeeded' } as BackupHistoryRecord
const attempt = (status: string) =>
  ({
    id: 'rst_1',
    backup_history_id: 'bkh_1',
    status,
  }) as RestoreHistoryRecord

function view(status: string) {
  return render(
    <RestoreHistoryTableView
      history={[attempt(status)]}
      backups={[backup]}
      isLoading={false}
      error={null}
      renderRetry={(b) => <button type="button">retry {b.id}</button>}
    />,
  )
}

describe('RestoreHistoryTableView retry', () => {
  it('offers the same backup again after a failed restore', () => {
    view('failed')
    expect(screen.getAllByText('retry bkh_1').length).toBeGreaterThan(0)
  })

  it('offers nothing after a succeeded restore', () => {
    view('succeeded')
    expect(screen.queryByText('retry bkh_1')).toBeNull()
  })
})

import { describe, expect, it } from 'vitest'
import { render, screen } from '@testing-library/react'
import { I18nextProvider } from 'react-i18next'
import i18n from '../../i18n'
import type { BackupHistoryRecord } from '../../types/backupHistory'
import { BackupSizeCell } from './BackupSizeCell'

const record: BackupHistoryRecord = {
  id: 'b1',
  resource_kind: 'database',
  target_id: 't1',
  status: 'succeeded',
  size_bytes: 1024,
  started_at: '2026-01-01T00:00:00Z',
}

const view = (r: BackupHistoryRecord) =>
  render(
    <I18nextProvider i18n={i18n}>
      <BackupSizeCell record={r} />
    </I18nextProvider>,
  )

describe('BackupSizeCell', () => {
  it('warns when the backup is far smaller than usual', async () => {
    view({ ...record, shrunk_percent: 80 })
    expect(await screen.findByText(/80% smaller/)).toBeInTheDocument()
  })

  it('labels a backup that held no files', async () => {
    view({ ...record, resource_kind: 'volume', empty: true })
    expect(await screen.findByText('Empty, no files')).toBeInTheDocument()
  })

  it('shows no warning for a normal backup', () => {
    view(record)
    expect(screen.queryByText(/smaller/)).not.toBeInTheDocument()
  })
})

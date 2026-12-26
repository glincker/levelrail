import { fireEvent, screen } from '@testing-library/react'
import i18next from 'i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { AttentionFeedItem } from '@/queries/attentionFeed'
import { renderWithQuery } from '@/test/renderWithQuery'
import en from '../../../locales/en/fixBackups.json'
import { RunDrillAgainAction } from './RunDrillAgainAction'
import { RunOverdueBackupAction } from './RunOverdueBackupAction'
import '@/i18n'

const run = vi.hoisted(() => vi.fn(() => Promise.resolve()))
vi.mock('@/lib/rowRuns', () => ({ runRowAction: run }))
vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ role: null, can: () => true }),
}))

let target = 't1'
vi.mock('@/queries/databases', () => ({
  databaseDetailQueryOptions: (name: string) => ({
    queryKey: ['db', name],
    queryFn: () => Promise.resolve({ backup_target_id: target }),
  }),
}))
vi.mock('@/queries/backupHistory', () => ({
  backupHistoryListQueryOptions: (name: string) => ({
    queryKey: ['history', name],
    queryFn: () => Promise.resolve([{ id: 'b1', status: 'succeeded' }]),
  }),
}))

i18next.addResourceBundle('en', 'fixBackups', en)

const feed = (link: string): AttentionFeedItem => ({
  id: 'backup_overdue:main',
  severity: 'warning',
  kind: 'backup_overdue',
  subject: 'main',
  title: '',
  detail: '',
  action: '',
  link,
})
const item = {} as never

afterEach(() => {
  target = 't1'
  run.mockClear()
})

describe('backup fixes on Status', () => {
  it('backs up the overdue database', async () => {
    renderWithQuery(
      <RunOverdueBackupAction item={item} feed={feed('/databases/main')} />,
    )
    fireEvent.click(await screen.findByRole('button', { name: /main/ }))
    expect(run).toHaveBeenCalledWith(
      'backup-now',
      'main',
      expect.anything(),
      expect.anything(),
    )
  })

  it('offers nothing for a volume backup or without a target', async () => {
    target = ''
    renderWithQuery(
      <>
        <RunOverdueBackupAction item={item} feed={feed('/apps/web')} />
        <RunOverdueBackupAction item={item} feed={feed('/databases/main')} />
      </>,
    )
    await Promise.resolve()
    expect(screen.queryByRole('button')).toBeNull()
  })

  it('runs the failed drill again', async () => {
    renderWithQuery(
      <RunDrillAgainAction item={item} feed={feed('/databases/main')} />,
    )
    fireEvent.click(await screen.findByRole('button', { name: /main/ }))
    expect(run).toHaveBeenCalledWith(
      'drill-now',
      'main',
      expect.anything(),
      expect.anything(),
    )
  })
})

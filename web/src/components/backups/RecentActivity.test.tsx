import type { ReactNode } from 'react'
import { QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { RecentActivity } from './RecentActivity'
import backupsEn from '../../locales/en/backups.json'
import { createTestQueryClient } from '@/test/testQueryClient'

const trigger = vi.fn()
const allowed = vi.hoisted(() => ({ value: true }))

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children?: ReactNode }) => <span>{children}</span>,
}))
vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ can: () => allowed.value }),
}))
vi.mock('../../queries/backupTargets', () => ({
  useBackupTargetsOptional: () => ({ data: [{ id: 'bkt_1', name: 'S3' }] }),
}))
vi.mock('../../queries/backupHistory', () => ({
  useTriggerBackup: () => ({ isPending: false, mutate: trigger }),
}))
vi.mock('../../queries/allBackupHistory', () => {
  const row = (id: string, status: string, size: number, name: string) => ({
    id,
    status,
    size_bytes: size,
    resource_kind: 'database',
    database_name: name,
    target_id: 'bkt_1',
    started_at: '2026-01-01T00:00:00Z',
  })
  const data = [
    row('b3', 'failed', 0, 'orders'),
    row('b2', 'succeeded', 150, 'users'),
    row('b1', 'succeeded', 100, 'users'),
  ]
  return {
    ALL_BACKUP_HISTORY_PAGE_SIZE: 50,
    allBackupHistoryKeys: { list: () => ['backups', 'list'] },
    fetchAllBackupHistory: vi.fn(),
    useAllBackupHistory: () => ({ data, isPending: false, isError: false }),
  }
})
vi.mock('../AnyBackupActions', () => ({
  AnyBackupDeleteDialog: () => null,
  AnyBackupDownloadLink: () => null,
  AnyBackupVerificationBadge: () => null,
}))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['backups'],
  defaultNS: 'backups',
  resources: { en: { backups: backupsEn } },
  interpolation: { escapeValue: false },
})

function open() {
  render(
    <I18nextProvider i18n={testI18n}>
      <QueryClientProvider client={createTestQueryClient()}>
        <RecentActivity />
      </QueryClientProvider>
    </I18nextProvider>,
  )
}

afterEach(() => {
  cleanup()
  trigger.mockReset()
  allowed.value = true
})

describe('RecentActivity', () => {
  it('shows the latest attempts without opening anything', () => {
    open()
    expect(screen.queryAllByText('orders').length).toBeGreaterThan(0)
  })

  it('filters to failed runs', () => {
    open()
    fireEvent.click(screen.getByRole('button', { name: 'Failed only' }))
    expect(screen.queryAllByText('users')).toHaveLength(0)
    expect(screen.queryAllByText('orders').length).toBeGreaterThan(0)
  })

  it('retries a failed row on its own target', () => {
    open()
    const [retry] = screen.getAllByRole('button', { name: /Try again/ })
    if (retry) fireEvent.click(retry)
    expect(trigger).toHaveBeenCalledWith('bkt_1', expect.anything())
  })

  it('offers no retry without the ability', () => {
    allowed.value = false
    open()
    expect(screen.queryByRole('button', { name: /Try again/ })).toBeNull()
  })

  it('shows the size change against the previous run', () => {
    open()
    expect(screen.getAllByText('+50% vs previous run').length).toBeGreaterThan(
      0,
    )
  })
})

import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { StatusHeader } from './StatusHeader'
import dbDailyEn from '../../../locales/en/dbDaily.json'
import databasesEn from '../../../locales/en/databases.json'
import type { DatabaseResource } from '../../../types/databaseDetail'

const trigger = vi.fn()
const allowed = vi.hoisted(() => ({ value: true }))

vi.mock('@tanstack/react-router', () => ({ Link: () => null }))
vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ can: () => allowed.value }),
}))
vi.mock('../../../queries/backupHistory', () => ({
  useBackupHistory: () => ({ data: [], isPending: false }),
  useTriggerBackup: () => ({ isPending: false, mutate: trigger }),
}))
vi.mock('../../../queries/databases', () => ({
  useStartDatabase: () => ({ isPending: false, mutate: vi.fn() }),
}))
vi.mock('../../../queries/databaseSleep', () => ({
  useDatabaseSleepActions: () => ({ wake: { isPending: false } }),
}))
vi.mock('../ConnectDrawer', () => ({ ConnectDrawer: () => null }))
vi.mock('../DatabaseSizeTrend', () => ({ DatabaseSizeTrend: () => null }))
vi.mock('../monitoring/DatabaseAlertsChip', () => ({
  DatabaseAlertsChip: () => null,
}))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['databases', 'dbDaily'],
  resources: { en: { databases: databasesEn, dbDaily: dbDailyEn } },
  interpolation: { escapeValue: false },
})

const database: DatabaseResource = {
  name: 'orders',
  engine: 'postgres',
  version: '16',
  backup_target_id: 'bkt_1',
  backup_skipped_at: '2026-01-01T00:00:00Z',
  backup_skip_reason: 'the database is stopped',
}

function show(db: DatabaseResource = database) {
  render(
    <I18nextProvider i18n={testI18n}>
      <StatusHeader database={db} conditions={[]} />
    </I18nextProvider>,
  )
}

afterEach(() => {
  cleanup()
  trigger.mockReset()
  allowed.value = true
})

describe('skipped backup banner', () => {
  it('shows the reason and backs up to the saved target', () => {
    show()
    expect(screen.getByText('the database is stopped')).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: 'Back up now' }))
    expect(trigger).toHaveBeenCalledWith('bkt_1', expect.anything())
  })

  it('hides the button without the ability', () => {
    allowed.value = false
    show()
    expect(screen.queryByRole('button', { name: 'Back up now' })).toBeNull()
  })
})

describe('paused schedule', () => {
  it('says the backups are paused', () => {
    show({ ...database, backup_schedule: '0 3 * * *', backup_paused: true })
    expect(screen.getByText('Backups paused')).toBeTruthy()
  })
})

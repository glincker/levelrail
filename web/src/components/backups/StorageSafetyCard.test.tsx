import { render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import backupsEn from '../../locales/en/backups.json'
import { StorageSafetyCard } from './StorageSafetyCard'

vi.mock('../../queries/backupCoverage', () => ({
  useAckBackupKey: () => ({ mutate: vi.fn(), isPending: false }),
}))
const refetch = vi.fn()
let health: Record<string, unknown> = { data: { targets: [] } }
vi.mock('../ApiErrorAlert', () => ({ ApiErrorAlert: () => null }))
vi.mock('../../queries/backupProtection', () => ({
  useBackupHealth: () => health,
  useRefreshBackupProtection: () => ({ mutate: vi.fn(), isPending: false }),
}))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['backups'],
  defaultNS: 'backups',
  resources: { en: { backups: backupsEn } },
  interpolation: { escapeValue: false },
})

describe('StorageSafetyCard', () => {
  it('shows the copy button and key hint without opening anything', () => {
    render(
      <I18nextProvider i18n={testI18n}>
        <StorageSafetyCard
          encryption={{
            enabled: true,
            key_stored_off_box: true,
            recipient: 'age1abc',
          }}
        />
      </I18nextProvider>,
    )
    expect(screen.getByRole('button', { name: 'Copy public key' })).toBeTruthy()
    expect(screen.getByText(/password manager/)).toBeTruthy()
  })

  it('offers Retry when target health fails to load', () => {
    health = { isError: true, error: new Error('boom'), refetch }
    render(
      <I18nextProvider i18n={testI18n}>
        <StorageSafetyCard
          encryption={{ enabled: false, key_stored_off_box: false }}
        />
      </I18nextProvider>,
    )
    screen.getByRole('button', { name: /retry/i }).click()
    expect(refetch).toHaveBeenCalled()
  })
})

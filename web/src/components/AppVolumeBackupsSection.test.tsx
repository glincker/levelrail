import { render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it } from 'vitest'
import { HookOutputs } from './AppVolumeBackupsSection'
import backupsEn from '../locales/en/backups.json'
import type { VolumeBackupRecord } from '../queries/volumeBackupHistory'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['backups'],
  defaultNS: 'backups',
  resources: { en: { backups: backupsEn } },
  interpolation: { escapeValue: false },
})

const record = {
  id: 'bkh_1',
  started_at: '2026-01-01T00:00:00Z',
} as VolumeBackupRecord

function show(records: VolumeBackupRecord[]) {
  return render(
    <I18nextProvider i18n={testI18n}>
      <HookOutputs records={records} />
    </I18nextProvider>,
  )
}

describe('HookOutputs', () => {
  it('shows the output as plain text', () => {
    show([{ ...record, hook_output: '<b>flush failed</b>' }])
    expect(screen.getByText('<b>flush failed</b>')).toBeTruthy()
  })

  it('renders nothing when the server omits it', () => {
    const { container } = show([record])
    expect(container.querySelector('details')).toBeNull()
  })
})

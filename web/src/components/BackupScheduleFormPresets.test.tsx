import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import backupsEn from '../locales/en/backups.json'
import { BackupScheduleFormView } from './BackupScheduleForm'
import { fromCron } from '../lib/cronSchedule'
import type { BackupTarget } from '../types/backupTarget'

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['backups'],
  defaultNS: 'backups',
  resources: { en: { backups: backupsEn } },
  interpolation: { escapeValue: false },
})

const TARGET = { id: 't1', name: 'Offsite', provider: 'local' } as BackupTarget

function renderForm(cron: string, onSubmit = vi.fn()) {
  render(
    <BackupScheduleFormView
      idPrefix="bs"
      values={{
        targetId: 't1',
        retain: '7',
        retainDays: '0',
        ...fromCron(cron),
      }}
      scheduled={false}
      summary=""
      targets={[TARGET]}
      submitPending={false}
      submitError={null}
      clearPending={false}
      onSubmit={onSubmit}
      onClear={vi.fn()}
    />,
  )
  return onSubmit
}

describe('BackupScheduleFormView presets', () => {
  it('submits the cron of the clicked preset and its retention', async () => {
    const user = userEvent.setup()
    const onSubmit = renderForm('0 3 * * *')

    expect(screen.getByRole('radio', { name: /nightly/i })).toBeChecked()
    await user.click(screen.getByRole('radio', { name: /every 6 hours/i }))
    await user.click(screen.getByRole('radio', { name: /last 30/i }))
    await user.click(
      screen.getByRole('button', { name: /enable scheduled backups/i }),
    )

    await waitFor(() => {
      expect(onSubmit).toHaveBeenCalled()
    })
    const values = onSubmit.mock.calls[0]?.[0] as {
      customCron: string
      frequency: string
      retain: string
    }
    expect(values.frequency).toBe('custom')
    expect(values.customCron).toBe('0 */6 * * *')
    expect(values.retain).toBe('30')
  })

  it('opens Advanced with a Custom card when the cron matches no preset', () => {
    renderForm('*/10 * * * *')

    expect(screen.getByRole('radio', { name: /custom/i })).toBeChecked()
    expect(screen.getByLabelText('Cron expression')).toHaveValue('*/10 * * * *')
  })
})

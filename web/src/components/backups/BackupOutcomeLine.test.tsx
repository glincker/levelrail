import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import backupsEn from '../../locales/en/backups.json'
import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { BackupOutcomeLine } from './BackupOutcomeLine'

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['backups'],
  defaultNS: 'backups',
  resources: { en: { backups: backupsEn } },
  interpolation: { escapeValue: false },
})

const NOW = Date.UTC(2026, 11, 29, 12, 0)

describe('BackupOutcomeLine', () => {
  it('names the subject, target, next run and retention', () => {
    const { container } = render(
      <BackupOutcomeLine
        name="shop-db"
        target="r2"
        cron="0 3 * * *"
        timezone=""
        retain="7"
        retainDays="0"
        now={NOW}
      />,
    )
    expect(container.textContent).toContain('shop-db')
    expect(container.textContent).toContain('r2')
    expect(container.textContent).toContain('Dec 30, 2026')
    expect(container.textContent).toContain('Copies kept: 7.')
    expect(screen.queryByText(/Every copy/)).toBeNull()
  })

  it('says nothing without a target', () => {
    const { container } = render(
      <BackupOutcomeLine
        name="shop-db"
        cron="0 3 * * *"
        timezone=""
        retain="0"
        retainDays="0"
      />,
    )
    expect(container.textContent).toBe('')
  })
})

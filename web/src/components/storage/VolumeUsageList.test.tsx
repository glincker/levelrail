import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import type { ReactNode } from 'react'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import storageEn from '../../locales/en/storage.json'
import { VolumeUsageList } from './VolumeUsageList'

vi.mock('@tanstack/react-router', () => ({
  Link: (p: { children: ReactNode; 'aria-label': string }) => (
    <a href="#volume" aria-label={p['aria-label']}>
      {p.children}
    </a>
  ),
}))

vi.mock('../../queries/volumeUsage', () => ({
  useVolumeUsage: () => ({
    data: [
      {
        app: 'web',
        volume: 'data',
        status: 'ok',
        percent: 91,
        alert_percent: 80,
      },
      { app: 'web', volume: 'logs', status: 'unmeasured' },
    ],
  }),
}))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['storage'],
  defaultNS: 'storage',
  resources: { en: { storage: storageEn } },
  interpolation: { escapeValue: false },
})

describe('VolumeUsageList', () => {
  it('shows a bar and level only for a measured volume, with row actions', () => {
    render(
      <I18nextProvider i18n={testI18n}>
        <VolumeUsageList />
      </I18nextProvider>,
    )
    expect(screen.getAllByRole('progressbar')).toHaveLength(1)
    expect(screen.getByText('Above the alert level')).toBeInTheDocument()
    expect(screen.queryByText('Within limit')).toBeNull()
    expect(
      screen.getByRole('link', { name: 'Clean up files in web/logs' }),
    ).toBeInTheDocument()
    expect(
      screen.getByRole('link', { name: 'Backups of web/logs' }),
    ).toBeInTheDocument()
  })

  it('filters volumes by app or volume name', async () => {
    render(
      <I18nextProvider i18n={testI18n}>
        <VolumeUsageList />
      </I18nextProvider>,
    )
    const user = userEvent.setup()
    await user.type(screen.getByRole('searchbox'), 'LOGS')
    expect(screen.queryByRole('progressbar')).toBeNull()
    await user.type(screen.getByRole('searchbox'), 'zz')
    expect(screen.getByRole('status')).toHaveTextContent('No volumes match.')
  })
})

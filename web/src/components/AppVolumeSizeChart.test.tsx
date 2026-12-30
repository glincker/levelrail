import { render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import backups from '../locales/en/backups.json'
import AppVolumeSizeChart from './AppVolumeSizeChart'

vi.mock('../queries/volumeSizeHistory', async (orig) => ({
  ...(await orig<typeof import('../queries/volumeSizeHistory')>()),
  useVolumeSizeHistory: () => ({
    data: {
      points: [
        { at: '2026-01-01T00:00:00Z', used_bytes: 1024 },
        { at: '2026-01-02T00:00:00Z', used_bytes: 3072 },
      ],
      from: new Date('2026-01-01T00:00:00Z'),
      to: new Date('2026-01-02T00:00:00Z'),
    },
    isLoading: false,
    error: null,
  }),
}))

vi.mock('../queries/chartNotes', () => ({
  useChartNoteMarkers: () => [],
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  resources: { en: { backups } },
  defaultNS: 'backups',
  interpolation: { escapeValue: false },
})

describe('AppVolumeSizeChart', () => {
  it('shows the range choices and the net growth', async () => {
    render(
      <I18nextProvider i18n={i18n}>
        <AppVolumeSizeChart appName="web" volume="data" />
      </I18nextProvider>,
    )
    expect(screen.getByRole('radio', { name: '7d' })).toBeChecked()
    expect(await screen.findByText(/^Up 2/)).toBeInTheDocument()
  })
})

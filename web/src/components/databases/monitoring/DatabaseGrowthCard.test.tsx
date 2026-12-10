import { render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import dbMonitoring from '../../../locales/en/dbMonitoring.json'
import { DatabaseGrowthCard } from './DatabaseGrowthCard'

vi.mock('../../../queries/databaseGrowth', async (orig) => ({
  ...(await orig<typeof import('../../../queries/databaseGrowth')>()),
  useDatabaseGrowth: () => ({
    data: {
      database: 'pg',
      engine: 'postgres',
      days: 30,
      interval_minutes: 360,
      retention_days: 90,
      series: [],
    },
    isLoading: false,
    error: null,
  }),
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  resources: { en: { dbMonitoring } },
  defaultNS: 'dbMonitoring',
  interpolation: { escapeValue: false },
})

describe('DatabaseGrowthCard', () => {
  it('shows the title and the empty note for a supported engine', () => {
    render(
      <I18nextProvider i18n={i18n}>
        <DatabaseGrowthCard databaseName="pg" engine="postgres" />
      </I18nextProvider>,
    )
    expect(screen.getByText('Table and index growth')).toBeInTheDocument()
    expect(screen.getByText(/every 360 minutes/)).toBeInTheDocument()
  })

  it('renders nothing for an unsupported engine', () => {
    const { container } = render(
      <I18nextProvider i18n={i18n}>
        <DatabaseGrowthCard databaseName="r" engine="redis" />
      </I18nextProvider>,
    )
    expect(container).toBeEmptyDOMElement()
  })
})

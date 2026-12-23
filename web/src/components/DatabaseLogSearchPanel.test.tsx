import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { useState } from 'react'
import { initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import observabilityEn from '../locales/en/observability.json'
import uiSharedEn from '../locales/en/uiShared.json'
import { DatabaseLogSearchPanel } from './DatabaseLogSearchPanel'
import type { DatabaseLogsSearch } from '../lib/observabilitySearch'

void i18next.use(initReactI18next).init({
  lng: 'en',
  ns: ['observability', 'uiShared'],
  resources: { en: { observability: observabilityEn, uiShared: uiSharedEn } },
  interpolation: { escapeValue: false },
})

vi.mock('../queries/databaseLogs', () => ({
  useDatabaseLogSearch: () => ({ data: [], isLoading: false, error: null }),
}))

function Harness() {
  const [search, setSearch] = useState<DatabaseLogsSearch>({})
  return (
    <DatabaseLogSearchPanel
      databaseName="orders-db"
      search={search}
      onSearchChange={(patch) => {
        setSearch((prev) => ({ ...prev, ...patch }))
      }}
    />
  )
}

describe('DatabaseLogSearchPanel', () => {
  it('downloads with the current query and time range', async () => {
    render(<Harness />)
    await userEvent.type(screen.getByRole('textbox'), 'boom')
    await vi.waitFor(() => {
      const href = screen
        .getByRole('link', { name: 'Download logs' })
        .getAttribute('href')
      expect(href).toContain('/api/v1/databases/orders-db/logs/download?')
      expect(href).toContain('q=boom')
      expect(href).toContain('from=')
    })
  })
})

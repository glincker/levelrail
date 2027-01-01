import { fireEvent, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { useState } from 'react'
import { initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import observabilityEn from '../locales/en/observability.json'
import uiSharedEn from '../locales/en/uiShared.json'
import inboxEn from '../locales/en/inbox.json'
import { DatabaseLogSearchPanel } from './DatabaseLogSearchPanel'
import type { DatabaseLogsSearch } from '../lib/observabilitySearch'

void i18next.use(initReactI18next).init({
  lng: 'en',
  ns: ['observability', 'uiShared', 'inbox'],
  resources: {
    en: {
      observability: observabilityEn,
      uiShared: uiSharedEn,
      inbox: inboxEn,
    },
  },
  interpolation: { escapeValue: false },
})

const result = vi.hoisted(() => ({
  error: null as Error | null,
  refetch: vi.fn(),
}))

vi.mock('../queries/databaseLogs', () => ({
  useDatabaseLogSearch: () => ({
    data: [],
    isLoading: false,
    error: result.error,
    refetch: result.refetch,
  }),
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

  it('retries a failed search', async () => {
    result.error = new Error('log store offline')
    render(<Harness />)
    expect(screen.getByRole('alert')).toHaveTextContent('log store offline')
    await userEvent.click(screen.getByRole('button', { name: inboxEn.retry }))
    expect(result.refetch).toHaveBeenCalled()
    result.error = null
  })

  it('keeps the absolute window picked in the download link', async () => {
    render(<Harness />)
    fireEvent.change(screen.getByLabelText('From'), {
      target: { value: '2026-09-01T10:00' },
    })
    fireEvent.change(screen.getByLabelText('To'), {
      target: { value: '2026-09-01T11:00' },
    })
    await userEvent.click(screen.getByRole('button', { name: 'Apply range' }))
    const from = encodeURIComponent(new Date('2026-09-01T10:00').toISOString())
    expect(
      screen.getByRole('link', { name: 'Download logs' }).getAttribute('href'),
    ).toContain(`from=${from}`)
  })
})

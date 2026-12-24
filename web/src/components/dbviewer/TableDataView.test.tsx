import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { TableDataView } from './TableDataView'
import databasesEn from '../../locales/en/databases.json'
import errorsEn from '../../locales/en/dbExplorerErrors.json'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['databases', 'dbExplorerErrors'],
  defaultNS: 'databases',
  resources: {
    en: { databases: databasesEn, dbExplorerErrors: errorsEn },
  },
  interpolation: { escapeValue: false },
})

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('TableDataView failed page', () => {
  it('keeps the filter inputs and clears back to an unfiltered request', async () => {
    const user = userEvent.setup()
    const fetchMock = vi.fn((url: string) =>
      Promise.resolve(
        url.includes('filters=')
          ? new Response(JSON.stringify({ error: 'bad filter' }), {
              status: 400,
            })
          : new Response(
              JSON.stringify({
                columns: ['id'],
                rows: [['1']],
                row_count: 1,
                has_more: false,
              }),
            ),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    render(
      <QueryClientProvider
        client={
          new QueryClient({ defaultOptions: { queries: { retry: false } } })
        }
      >
        <I18nextProvider i18n={testI18n}>
          <TableDataView
            databaseName="main"
            engine="postgres"
            schema="public"
            table="users"
          />
        </I18nextProvider>
      </QueryClientProvider>,
    )
    const input = await screen.findByRole('textbox')
    await user.type(input, 'x')
    expect(await screen.findByRole('alert')).toBeInTheDocument()
    expect(screen.getByRole('textbox')).toHaveValue('x')

    fetchMock.mockClear()
    await user.click(
      screen.getByRole('button', { name: errorsEn.clearFilters }),
    )
    await waitFor(() => {
      expect(screen.queryByRole('alert')).not.toBeInTheDocument()
    })
    expect(screen.getByRole('textbox')).toHaveValue('')
    for (const [url] of fetchMock.mock.calls)
      expect(url).not.toContain('filters=')
  })
})

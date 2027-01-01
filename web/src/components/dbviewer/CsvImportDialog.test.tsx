import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { QueryClientProvider } from '@tanstack/react-query'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, expect, it, vi } from 'vitest'
import { createTestQueryClient } from '@/test/testQueryClient'
import common from '../../locales/en/common.json'
import dbCsvImport from '../../locales/en/dbCsvImport.json'
import { oversizedFile } from '../../test/badFiles'
import { CsvImportDialog } from './CsvImportDialog'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  resources: { en: { common, dbCsvImport } },
  defaultNS: 'dbCsvImport',
  interpolation: { escapeValue: false },
})

const add = vi.hoisted(() => vi.fn())
vi.mock('@/components/ui/toast', () => ({ toast: { add } }))

afterEach(() => {
  add.mockClear()
  vi.unstubAllGlobals()
})

it.each([
  [1, '1 row added'],
  [undefined, dbCsvImport.doneUnknown],
])(
  'previews, moves a match and imports (count %s)',
  async (inserted, title) => {
    const user = userEvent.setup()
    const bodies: Record<string, unknown>[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((_url: string, init: RequestInit) => {
        const body = JSON.parse(init.body as string) as Record<string, unknown>
        bodies.push(body)
        return Promise.resolve(
          Response.json({
            applied: !body.dry_run,
            file_columns: ['id', 'mail'],
            table_columns: ['id', 'email'],
            columns: { id: 'id', mail: '' },
            rows: 1,
            sample: [['1', 'a@example.com']],
            inserted: body.dry_run ? undefined : inserted,
          }),
        )
      }),
    )
    const onClose = vi.fn()
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <I18nextProvider i18n={i18n}>
          <CsvImportDialog
            databaseName="main"
            schema="public"
            table="users"
            onClose={onClose}
          />
        </I18nextProvider>
      </QueryClientProvider>,
    )
    const csv = 'id;mail\n1;a@example.com\n'
    await user.upload(
      screen.getByLabelText('CSV file'),
      new File([csv], 'users.csv', { type: 'text/csv' }),
    )
    expect(await screen.findByText('a@example.com')).toBeInTheDocument()
    expect(bodies).toEqual([
      {
        csv,
        delimiter: ';',
        no_header: false,
        empty_text: false,
        dry_run: true,
      },
    ])

    const mail = screen.getByLabelText('Table column for mail')
    await user.selectOptions(mail, 'id')
    expect(screen.getByLabelText('Table column for id')).toHaveValue('')
    await user.selectOptions(mail, 'email')
    await user.click(screen.getByRole('button', { name: 'Import 1 row' }))
    await waitFor(() => {
      expect(onClose).toHaveBeenCalled()
    })
    expect(bodies[1]).toMatchObject({
      confirm: 'main',
      columns: { id: '', mail: 'email' },
    })
    expect(add).toHaveBeenCalledWith({ title, type: 'success' })
  },
)

it('refuses an oversized CSV without sending it', async () => {
  const fetchMock = vi.fn()
  vi.stubGlobal('fetch', fetchMock)
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={i18n}>
        <CsvImportDialog
          databaseName="main"
          schema="public"
          table="users"
          onClose={vi.fn()}
        />
      </I18nextProvider>
    </QueryClientProvider>,
  )
  fireEvent.change(screen.getByLabelText('CSV file'), {
    target: { files: [oversizedFile('big.csv')] },
  })
  expect(await screen.findByRole('alert')).toHaveTextContent(
    'big.csv is too large to read here.',
  )
  expect(fetchMock).not.toHaveBeenCalled()
})

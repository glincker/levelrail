import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { QueryClientProvider } from '@tanstack/react-query'
import { toast } from '@/components/ui/toast'
import { createTestQueryClient } from '@/test/testQueryClient'
import type { ReactNode } from 'react'
import type { ActionMenuItem } from '@/components/kit'
import type { DatabaseListEntry } from '../types/databaseDetail'
import databasesEn from '../locales/en/databases.json'
import { DatabasesTable } from './DatabasesTable'

const start = vi.fn(() => Promise.resolve())
const retry = vi.fn(() => Promise.resolve())

vi.mock('../queries/databases', async (importOriginal) => ({
  ...(await importOriginal()),
  useStartDatabase: () => ({ mutateAsync: start }),
  invalidateOneDatabase: () => Promise.resolve(),
}))
vi.mock('../queries/databaseProvision', () => ({
  useRetryProvision: () => ({ mutateAsync: retry }),
}))
vi.mock('@tanstack/react-router', () => ({
  useNavigate: () => vi.fn(),
  Link: () => null,
}))
vi.mock('@/components/ui/responsive-table', () => ({
  ROW_LINK_OVERLAY: '',
  ResponsiveTable: ({
    rows,
    actions,
  }: {
    rows: DatabaseListEntry[]
    actions: (db: DatabaseListEntry) => ActionMenuItem[]
  }) =>
    rows.flatMap((db) =>
      actions(db).map((item) => (
        <button key={`${db.name}:${item.id}`} onClick={item.onSelect}>
          {`${db.name}:${item.id}`}
        </button>
      )),
    ),
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['databases'],
  defaultNS: 'databases',
  resources: { en: { databases: databasesEn } },
})

const queryClient = createTestQueryClient()

function Providers({ children }: Readonly<{ children: ReactNode }>) {
  return (
    <QueryClientProvider client={queryClient}>
      <I18nextProvider i18n={i18n}>{children}</I18nextProvider>
    </QueryClientProvider>
  )
}

function db(
  name: string,
  extra: Partial<DatabaseListEntry> = {},
): DatabaseListEntry {
  return {
    name,
    engine: 'postgres',
    version: '16',
    status: { label: 'Running', variant: 'success' },
    ...extra,
  }
}

describe('DatabasesTable row actions', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    render(
      <Providers>
        <DatabasesTable
          databases={[
            db('up'),
            db('off', { suspended: true }),
            db('nap', { suspended: true, sleeping: true }),
            db('ext', {
              suspended: true,
              external: {} as DatabaseListEntry['external'],
            }),
            db('bad', { provision_state: 'failed' }),
          ]}
        />
      </Providers>,
    )
  })

  it('offers start, wake and retry only where they apply', () => {
    const extra = screen
      .getAllByRole('button')
      .map((b) => b.textContent)
      .filter((id) => /:(start|wake|retrySetup)$/.test(id ?? ''))
    expect(extra).toEqual(['off:start', 'nap:wake', 'bad:retrySetup'])
  })

  it('starts the database and retries the failed setup', async () => {
    fireEvent.click(screen.getByText('off:start'))
    fireEvent.click(screen.getByText('bad:retrySetup'))
    expect(start).toHaveBeenCalledWith('off')
    await waitFor(() => {
      expect(retry).toHaveBeenCalledWith({})
    })
  })

  it('toasts the server error when copying the connection fails', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(JSON.stringify({ error: 'boom' }), { status: 500 }),
        ),
      ),
    )
    const add = vi.spyOn(toast, 'add')
    fireEvent.click(screen.getByText('up:copy'))
    await waitFor(() => {
      expect(add).toHaveBeenCalledWith({ title: 'boom', type: 'error' })
    })
    add.mockRestore()
    vi.unstubAllGlobals()
  })
})

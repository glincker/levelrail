import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import { ConsoleSidebar } from './ConsoleSidebar'
import databasesEn from '../../locales/en/databases.json'
import errorsEn from '../../locales/en/dbExplorerErrors.json'

const remove = vi.fn()
const clear = vi.fn()

vi.mock('../../queries/databaseViewer', () => ({
  useSavedQueries: () => ({
    data: [{ id: 'q1', name: 'Signups', sql: 'select 1' }],
    isLoading: false,
  }),
  useQueryHistory: () => ({
    data: [
      {
        id: 'h1',
        sql: 'select 2',
        created_at: '2026-12-01T00:00:00Z',
        duration_ms: 1,
        ok: true,
      },
    ],
    isLoading: false,
  }),
  useQueryWatches: () => ({ data: [] }),
  useDeleteSavedQuery: () => ({ mutate: remove, isPending: false }),
  useClearQueryHistory: () => ({ mutate: clear, isPending: false }),
}))
vi.mock('./QueryWatchControl', () => ({ QueryWatchControl: () => null }))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['databases', 'dbExplorerErrors', 'common'],
  defaultNS: 'databases',
  resources: {
    en: { databases: databasesEn, dbExplorerErrors: errorsEn },
  },
  interpolation: { escapeValue: false },
})

describe('ConsoleSidebar', () => {
  it('sends nothing until the delete or clear is confirmed', async () => {
    const user = userEvent.setup()
    render(
      <I18nextProvider i18n={testI18n}>
        <ConsoleSidebar databaseName="main" onOpen={vi.fn()} />
      </I18nextProvider>,
    )
    await user.click(
      screen.getByRole('button', {
        name: databasesEn.viewer.console.saved.delete,
      }),
    )
    expect(remove).not.toHaveBeenCalled()
    await user.click(
      screen.getByRole('button', { name: errorsEn.deleteSaved.confirm }),
    )
    expect(remove).toHaveBeenCalledWith('q1', expect.anything())
    await user.keyboard('{Escape}')

    await user.click(
      screen.getByRole('button', {
        name: databasesEn.viewer.console.history.clear,
      }),
    )
    expect(clear).not.toHaveBeenCalled()
  })
})

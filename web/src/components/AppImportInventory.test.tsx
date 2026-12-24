import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AppImportInventory } from './AppImportInventory'
import migrationEn from '../locales/en/migration.json'
import type { AppImportSession, AppImportState } from '../queries/appImport'
import { createTestQueryClient } from '@/test/testQueryClient'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['migration'],
  defaultNS: 'migration',
  resources: { en: { migration: migrationEn } },
  interpolation: { escapeValue: false },
})

function session(state: AppImportState): AppImportSession {
  return {
    id: 'appimp-1',
    connected: true,
    running: false,
    counts: {},
    databases: [],
    items: [
      {
        source_id: 'a',
        name: 'web',
        target: 'web',
        kind: 'app',
        state,
        selected: true,
        entry: {
          source_id: 'a',
          name: 'web',
          kind: 'app',
          source: 'image',
          image: 'webimg:1',
          env: { plain: 0, secret: 0, empty: 0 },
          verdict: 'ready',
          databases: [
            { source_id: 'd', name: 'pg', host: 'pg', target: 'main-db' },
          ],
        },
      },
    ],
  } as unknown as AppImportSession
}

function show(state: AppImportState) {
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={testI18n}>
        <AppImportInventory session={session(state)} onNext={() => undefined} />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

afterEach(() => vi.unstubAllGlobals())

describe('AppImportInventory database link', () => {
  it('links the moved database to the staged app', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve({
        ok: true,
        status: 200,
        json: () => Promise.resolve({ env_var: 'DATABASE_URL', field: 'url' }),
      }),
    )
    vi.stubGlobal('fetch', fetchMock)
    show('staged')
    await userEvent.click(
      screen.getByRole('button', { name: 'Link to web (main-db)' }),
    )
    expect(await screen.findByText('main-db linked to web')).toBeTruthy()
    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/databases/main-db/links',
      expect.objectContaining({ method: 'POST' }),
    )
  })

  it('offers no link before the app exists', () => {
    show('planned')
    expect(screen.queryByRole('button', { name: /Link to/ })).toBeNull()
  })
})

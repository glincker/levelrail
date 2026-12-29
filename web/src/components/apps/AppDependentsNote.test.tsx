import { render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import commonEn from '../../locales/en/common.json'
import { AppDependentsNote } from './AppDependentsNote'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['common'],
  defaultNS: 'common',
  resources: { en: { common: commonEn } },
  interpolation: { escapeValue: false },
})

function renderNote(response: Response) {
  vi.stubGlobal(
    'fetch',
    vi.fn(() => Promise.resolve(response)),
  )
  render(
    <QueryClientProvider
      client={
        new QueryClient({ defaultOptions: { queries: { retry: false } } })
      }
    >
      <I18nextProvider i18n={testI18n}>
        <AppDependentsNote name="api" open />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

describe('AppDependentsNote', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('names the apps that depend on the one being removed', async () => {
    renderNote(
      new Response(
        JSON.stringify({
          nodes: [
            { id: 'app:api', kind: 'app', label: 'api' },
            { id: 'app:worker', kind: 'app', label: 'worker' },
          ],
          edges: [{ from: 'app:worker', to: 'app:api', kind: 'depends_on' }],
        }),
      ),
    )
    expect(await screen.findByText(/worker/)).toBeTruthy()
  })

  it('says so when the check fails', async () => {
    renderNote(new Response('{}', { status: 500 }))
    expect(await screen.findByText(/Could not check/)).toBeTruthy()
  })
})

import { render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import commonEn from '../locales/en/common.json'
import { DeleteAppDialog } from './DeleteAppDialog'

vi.mock('@tanstack/react-router', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@tanstack/react-router')>()),
  useNavigate: () => vi.fn(),
}))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['common'],
  defaultNS: 'common',
  resources: { en: { common: commonEn } },
  interpolation: { escapeValue: false },
})

function openDialog(backupCount: number) {
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string) => {
      if (url.endsWith('/backups/coverage'))
        return Promise.resolve(
          new Response(
            JSON.stringify({
              resources: [
                {
                  kind: 'volume',
                  app_name: 'web',
                  name: 'data',
                  backup_count: backupCount,
                },
              ],
              defaults: { retain_days: 30 },
            }),
          ),
        )
      if (url.endsWith('/apps/web'))
        return Promise.resolve(
          new Response(
            JSON.stringify({
              domains: ['web.test'],
              volumes: [{ name: 'data' }],
            }),
          ),
        )
      return Promise.resolve(new Response('{}', { status: 200 }))
    }),
  )
  render(
    <QueryClientProvider
      client={
        new QueryClient({ defaultOptions: { queries: { retry: false } } })
      }
    >
      <I18nextProvider i18n={testI18n}>
        <DeleteAppDialog name="web" control={{ open: true }} />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('DeleteAppDialog backup retention line', () => {
  it('leaves backups out when the app has none', async () => {
    openDialog(0)
    expect(await screen.findByText(/You lose: 1 domain\./)).toBeInTheDocument()
    expect(screen.queryByText(/backups stay/)).not.toBeInTheDocument()
  })

  it('says how long existing backups stay', async () => {
    openDialog(2)
    expect(await screen.findByText(/backups stay 30 days/)).toBeInTheDocument()
  })
})

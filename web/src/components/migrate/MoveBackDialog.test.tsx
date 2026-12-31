import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import en from '../../locales/en/adoptExport.json'
import { MoveBackDialog } from './MoveBackDialog'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['adoptExport'],
  resources: { en: { adoptExport: en } },
  interpolation: { escapeValue: false },
})

describe('MoveBackDialog', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('loads the files only when opened and shows them', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(
        new Response(
          JSON.stringify({
            files: [{ name: 'docker-compose.yml', content: 'services: {}' }],
          }),
        ),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    render(
      <QueryClientProvider client={new QueryClient()}>
        <I18nextProvider i18n={i18n}>
          <MoveBackDialog app="shop" />
        </I18nextProvider>
      </QueryClientProvider>,
    )
    expect(fetchMock).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: en.button }))
    expect(await screen.findByText('docker-compose.yml')).toBeTruthy()
    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/migration/adopt/in-place/export?app=shop',
      { signal: expect.any(AbortSignal) as AbortSignal },
    )
  })
})

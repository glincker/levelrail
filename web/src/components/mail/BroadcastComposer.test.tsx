import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import en from '../../locales/en/mail.json'
import { BroadcastComposer } from './BroadcastComposer'

vi.mock('./TemplatePreview', () => ({ TemplatePreview: () => null }))
vi.mock('./TokenPanel', () => ({ TokenPanel: () => null }))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['mail'],
  defaultNS: 'mail',
  resources: { en: { mail: en } },
  interpolation: { escapeValue: false },
})

afterEach(() => vi.unstubAllGlobals())

describe('BroadcastComposer', () => {
  it('shows a failed audience load with a retry', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(
          url.includes('/mail/groups')
            ? new Response('{}', { status: 500 })
            : new Response(JSON.stringify({ templates: [] })),
        ),
      ),
    )
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    render(
      <QueryClientProvider client={client}>
        <I18nextProvider i18n={i18n}>
          <BroadcastComposer open onOpenChange={() => undefined} />
        </I18nextProvider>
      </QueryClientProvider>,
    )
    expect(await screen.findByRole('button', { name: /retry/i })).toBeTruthy()
  })
})

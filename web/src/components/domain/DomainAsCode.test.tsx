import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import proxyAsCode from '../../locales/en/proxyAsCode.json'
import { DomainAsCode } from './DomainAsCode'
import { jsonResponse } from './testUtils'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['proxyAsCode'],
  defaultNS: 'proxyAsCode',
  resources: { en: { proxyAsCode } },
  interpolation: { escapeValue: false },
})

async function openDialog(response: Response) {
  const fetchMock = vi.fn<(url: string) => Promise<Response>>(() =>
    Promise.resolve(response),
  )
  vi.stubGlobal('fetch', fetchMock)
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={client}>
        <DomainAsCode app="web" domain="app.example.com" />
      </QueryClientProvider>
    </I18nextProvider>,
  )
  expect(fetchMock).not.toHaveBeenCalled()
  await userEvent.click(
    screen.getByRole('button', { name: proxyAsCode.domain.open }),
  )
  return fetchMock
}

describe('DomainAsCode', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('shows the document and what was left out', async () => {
    const fetchMock = await openDialog(
      jsonResponse({
        files: [{ name: 'domain.yaml', content: 'kind: Domain\n' }],
        warnings: ['domain app.example.com: accessGate is not readable'],
      }),
    )
    expect(
      await screen.findByText(/accessGate is not readable/),
    ).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: proxyAsCode.domain.copy }),
    ).toBeEnabled()
    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/export?app=web&domain=app.example.com',
      { signal: expect.any(AbortSignal) as AbortSignal },
    )
  })

  it('explains a missing permission without a retry', async () => {
    await openDialog(jsonResponse({ error: 'forbidden' }, 403))
    expect(
      await screen.findByText(proxyAsCode.domain.deniedTitle),
    ).toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: proxyAsCode.domain.retry }),
    ).not.toBeInTheDocument()
  })
})

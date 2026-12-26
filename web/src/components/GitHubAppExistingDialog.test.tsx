import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { GitHubAppExistingDialog } from './GitHubAppExistingDialog'
import settingsEn from '../locales/en/settings.json'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['settings'],
  defaultNS: 'settings',
  resources: { en: { settings: settingsEn } },
  interpolation: { escapeValue: false },
})

const KEY = '-----BEGIN RSA PRIVATE KEY-----\nsecret\n'

const found = {
  app_id: 42,
  name: 'my-app',
  owner_login: 'octocat',
  missing_permissions: [{ name: 'contents', required: 'read' }],
  installations: [],
}

afterEach(() => vi.unstubAllGlobals())

describe('GitHubAppExistingDialog', () => {
  it('shows gaps, then clears the key on connect and caches it nowhere', async () => {
    const fetchMock = vi.fn((url: string) =>
      Promise.resolve(
        url.endsWith('/preview')
          ? new Response(JSON.stringify(found), { status: 200 })
          : new Response(JSON.stringify({ error: 'nope' }), { status: 502 }),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    const client = new QueryClient()
    render(
      <QueryClientProvider client={client}>
        <I18nextProvider i18n={testI18n}>
          <GitHubAppExistingDialog onOpenChange={() => {}} />
        </I18nextProvider>
      </QueryClientProvider>,
    )
    const key = screen.getByLabelText<HTMLTextAreaElement>(/private key/i)
    fireEvent.change(screen.getByLabelText('App ID'), {
      target: { value: '42' },
    })
    fireEvent.change(key, { target: { value: KEY } })
    fireEvent.click(screen.getByRole('button', { name: 'Check App' }))

    expect(await screen.findByText(/contents: needs read/)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Connect' }))

    expect(key.value).toBe('')
    await waitFor(() => expect(screen.getByRole('alert')).toBeInTheDocument())
    expect(fetchMock).toHaveBeenCalledTimes(2)
    expect(client.getMutationCache().getAll()).toHaveLength(0)
    expect(client.getQueryCache().getAll()).toHaveLength(0)
  })
})

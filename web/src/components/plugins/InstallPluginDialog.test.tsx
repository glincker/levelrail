import { QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import en from '../../locales/en/plugins.json'
import { InstallPluginDialog } from './InstallPluginDialog'
import { createTestQueryClient } from '@/test/testQueryClient'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['plugins'],
  defaultNS: 'plugins',
  resources: { en: { plugins: en } },
  interpolation: { escapeValue: false },
})

function renderDialog(response: () => Response) {
  vi.stubGlobal(
    'fetch',
    vi.fn(() => Promise.resolve(response())),
  )
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={i18n}>
        <InstallPluginDialog open onClose={vi.fn()} onInstalled={vi.fn()} />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

afterEach(() => vi.unstubAllGlobals())

describe('InstallPluginDialog trusted keys', () => {
  it('shows a failed load with a retry, not "no keys"', async () => {
    renderDialog(() => new Response('{}', { status: 500 }))
    expect(await screen.findByRole('button', { name: /retry/i })).toBeTruthy()
    expect(screen.queryByText(en.installDialog.noKeys)).toBeNull()
  })

  it('says there are no keys after an empty answer', async () => {
    renderDialog(() => new Response('[]', { status: 200 }))
    expect(await screen.findByText(en.installDialog.noKeys)).toBeTruthy()
  })
})

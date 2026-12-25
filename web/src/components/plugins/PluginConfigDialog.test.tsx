import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import en from '../../locales/en/pluginConfig.json'
import { PluginConfigDialog } from './PluginConfigDialog'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['pluginConfig'],
  defaultNS: 'pluginConfig',
  resources: { en: { pluginConfig: en } },
  interpolation: { escapeValue: false },
})

afterEach(() => vi.unstubAllGlobals())

const field = (name: string, type: string, secret = false) => ({
  name,
  type,
  secret,
  required: false,
})

function open() {
  const saved: unknown[] = []
  const view = {
    plugin: 'example',
    config: { pin: '__unchanged_secret__' },
    secret_set: ['pin'],
    schema: [field('pin', 'string', true), field('room', 'integer')],
    schema_available: true,
    needs_settings: [],
    revision: 'r1',
  }
  vi.stubGlobal(
    'fetch',
    vi.fn((_url: string, init?: RequestInit) => {
      if (init?.method === 'PUT' && typeof init.body === 'string') {
        saved.push((JSON.parse(init.body) as { config: unknown }).config)
      }
      return Promise.resolve(new Response(JSON.stringify(view)))
    }),
  )
  render(
    <QueryClientProvider client={new QueryClient()}>
      <I18nextProvider i18n={i18n}>
        <PluginConfigDialog name="example" onClose={() => undefined} />
      </I18nextProvider>
    </QueryClientProvider>,
  )
  return saved
}

describe('PluginConfigDialog', () => {
  it('sends null for a hidden value that was removed', async () => {
    const saved = open()
    fireEvent.click(await screen.findByRole('button', { name: en.clearSecret }))
    expect(screen.getByText(en.clearPending)).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: en.save }))
    await waitFor(() => expect(saved).toEqual([{ pin: null }]))
  })

  it('refuses a whole number it would round', async () => {
    const saved = open()
    fireEvent.change(await screen.findByLabelText('room'), {
      target: { value: '9007199254740993' },
    })
    fireEvent.click(screen.getByRole('button', { name: en.save }))
    expect(await screen.findByText(en.inexactNumber)).toBeTruthy()
    expect(saved).toEqual([])
  })
})

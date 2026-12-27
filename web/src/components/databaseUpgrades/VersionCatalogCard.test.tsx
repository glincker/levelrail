import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, expect, it, vi } from 'vitest'
import { createTestQueryClient } from '@/test/testQueryClient'
import en from '../../locales/en/databaseUpgrades.json'
import { VersionCatalogCard } from './VersionCatalogCard'

const granted = vi.hoisted(() => ({ abilities: [] as string[] }))
vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({
    can: (a: string) => granted.abilities.includes(a),
  }),
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['databaseUpgrades'],
  defaultNS: 'databaseUpgrades',
  resources: { en: { databaseUpgrades: en } },
  interpolation: { escapeValue: false },
})

function show() {
  vi.stubGlobal(
    'fetch',
    vi.fn((_url: string, init?: RequestInit) =>
      Promise.resolve(
        init?.method === 'POST'
          ? new Response(JSON.stringify({ error: 'catalog unreachable' }), {
              status: 502,
            })
          : new Response(JSON.stringify({ remote_enabled: true })),
      ),
    ),
  )
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={i18n}>
        <VersionCatalogCard />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
})

it('offers the switch to root only', async () => {
  granted.abilities = ['write:sensitive']
  show()
  expect(await screen.findByText(en.catalog.remoteOn)).toBeInTheDocument()
  expect(screen.queryByRole('switch')).not.toBeInTheDocument()
})

it('shows a refresh error as sent', async () => {
  granted.abilities = ['write:sensitive']
  show()
  await userEvent.click(
    await screen.findByRole('button', { name: en.catalog.refresh }),
  )
  expect(await screen.findByText('catalog unreachable')).toBeInTheDocument()
})

it('retries after a load error', async () => {
  granted.abilities = []
  const fetchMock = vi
    .fn()
    .mockResolvedValueOnce(
      new Response(JSON.stringify({ error: 'boom' }), { status: 500 }),
    )
    .mockResolvedValue(new Response(JSON.stringify({ remote_enabled: true })))
  vi.stubGlobal('fetch', fetchMock)
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={i18n}>
        <VersionCatalogCard />
      </I18nextProvider>
    </QueryClientProvider>,
  )
  await userEvent.click(
    await screen.findByRole('button', { name: en.catalog.retry }),
  )
  expect(await screen.findByText(en.catalog.remoteOn)).toBeInTheDocument()
})

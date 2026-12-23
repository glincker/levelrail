import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import extensionsEn from '../../locales/en/extensions.json'
import { PROVIDER_CATALOG_FIXTURE } from '../../dev/fixtures/providerCatalog'
import type { CredentialField } from '../../lib/nodeProviders/catalog'
import { PluginCredentialForm } from './PluginCredentialForm'
import { PluginProviderTiles } from './PluginProviderTiles'

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['extensions', 'settings'],
  defaultNS: 'extensions',
  resources: { en: { extensions: extensionsEn, settings: {} } },
  interpolation: { escapeValue: false },
})

let allowed = true
vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ role: 'admin', can: () => allowed }),
}))
vi.mock('../kit/useUrlDialog', () => ({
  useUrlDialog: () => ({ isOpen: false, open: vi.fn(), close: vi.fn() }),
}))
vi.mock('../kit/UrlDialog', () => ({ UrlDialog: () => null }))

const bodies: unknown[] = []

function wrap(node: React.ReactNode) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(<QueryClientProvider client={qc}>{node}</QueryClientProvider>)
}

beforeEach(() => {
  allowed = true
  bodies.length = 0
  vi.stubGlobal(
    'fetch',
    vi.fn((_url: string, init?: RequestInit) => {
      if (init?.method === 'POST') {
        bodies.push(
          JSON.parse(typeof init.body === 'string' ? init.body : '{}'),
        )
        return Promise.resolve(new Response('{}'))
      }
      return Promise.resolve(
        new Response(JSON.stringify(PROVIDER_CATALOG_FIXTURE)),
      )
    }),
  )
})
afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe('PluginProviderTiles', () => {
  it('lists installed and installable plugin providers but no built in', async () => {
    wrap(<PluginProviderTiles />)
    expect(await screen.findByText('Scaleway')).toBeTruthy()
    expect(screen.getByText('Fake cloud')).toBeTruthy()
    expect(screen.queryByText('hetzner')).toBeNull()
    expect(
      screen.getByRole('button', { name: 'Connect Fake cloud' }),
    ).toBeTruthy()
  })

  it('opens the install sheet and keeps Install disabled for a viewer', async () => {
    allowed = false
    wrap(<PluginProviderTiles />)
    await userEvent.click(
      await screen.findByRole('button', { name: 'Install Scaleway' }),
    )
    expect(
      await screen.findByText('Only an admin can install provider plugins.'),
    ).toBeTruthy()
  })
})

describe('PluginCredentialForm', () => {
  const fields: CredentialField[] = [
    {
      name: 'user',
      label: 'User',
      secret: false,
      required: true,
      placeholder: '',
    },
    {
      name: 'token',
      label: 'Token',
      secret: true,
      required: true,
      placeholder: '',
    },
  ]

  it('masks secret fields and clears them after saving', async () => {
    const onSaved = vi.fn()
    wrap(
      <PluginCredentialForm
        provider="fake-cloud"
        fields={fields}
        onSaved={onSaved}
      />,
    )
    const token = screen.getByLabelText<HTMLInputElement>(/^Token/)
    expect(token.type).toBe('password')
    await userEvent.type(screen.getByLabelText(/^User/), 'dana')
    await userEvent.type(token, 's3cret')
    await userEvent.click(
      screen.getByRole('button', { name: 'Save and connect' }),
    )
    await waitFor(() => expect(onSaved).toHaveBeenCalled())
    expect(token.value).toBe('')
    expect(bodies[0]).toMatchObject({
      provider: 'fake-cloud',
      credentials: { user: 'dana', token: 's3cret' },
    })
  })
})

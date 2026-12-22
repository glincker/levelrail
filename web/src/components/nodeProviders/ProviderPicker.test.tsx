import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import extensionsEn from '../../locales/en/extensions.json'
import { makeProvider } from '../../dev/fixtures/factories'
import { PROVIDER_CATALOG_FIXTURE } from '../../dev/fixtures/providerCatalog'
import { ProviderPicker } from './ProviderPicker'

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['extensions', 'settings', 'nodes'],
  defaultNS: 'settings',
  resources: { en: { extensions: extensionsEn, settings: {}, nodes: {} } },
  interpolation: { escapeValue: false },
})

vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ role: 'admin', can: () => true }),
}))

const PROVIDERS = [
  makeProvider('hetzner', true),
  makeProvider('oracle', false),
  makeProvider('aws', false),
]

function renderPicker(onPick = vi.fn()) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={qc}>
      <ProviderPicker
        providers={PROVIDERS}
        label="Connect a cloud"
        onPick={onPick}
      />
    </QueryClientProvider>,
  )
  return onPick
}

beforeEach(() => {
  vi.stubGlobal(
    'fetch',
    vi.fn(() =>
      Promise.resolve(new Response(JSON.stringify(PROVIDER_CATALOG_FIXTURE))),
    ),
  )
})
afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe('ProviderPicker', () => {
  it('groups built in, installed and installable providers', async () => {
    renderPicker()
    await userEvent.click(
      screen.getByRole('button', { name: /connect a cloud/i }),
    )
    expect(await screen.findByText('Plugins you can install')).toBeTruthy()
    expect(screen.getByRole('option', { name: /scaleway/i })).toBeTruthy()
    expect(screen.getByRole('option', { name: /fake cloud/i })).toBeTruthy()
    expect(screen.getByRole('option', { name: /hetzner/i })).toBeTruthy()
  })

  it('disables a provider that needs a newer Levelrail', async () => {
    renderPicker()
    await userEvent.click(
      screen.getByRole('button', { name: /connect a cloud/i }),
    )
    const row = await screen.findByRole('option', {
      name: /alibaba cloud \(legacy\)/i,
    })
    expect(row.getAttribute('aria-disabled')).toBe('true')
  })

  it('filters by name and opens the install sheet for an installable row', async () => {
    const onPick = renderPicker()
    await userEvent.click(
      screen.getByRole('button', { name: /connect a cloud/i }),
    )
    await screen.findByRole('option', { name: /scaleway/i })
    await userEvent.type(screen.getByRole('combobox'), 'scale')
    expect(screen.queryByRole('option', { name: /tencent/i })).toBeNull()
    await userEvent.click(screen.getByRole('option', { name: /scaleway/i }))
    expect(await screen.findByText('Install Scaleway')).toBeTruthy()
    expect(onPick).not.toHaveBeenCalled()
  })
})

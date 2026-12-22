import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import extensionsEn from '../../locales/en/extensions.json'
import type { ProviderCatalogEntry } from '../../lib/nodeProviders/catalog'
import { InstallSheet } from './InstallSheet'

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['extensions'],
  defaultNS: 'extensions',
  resources: { en: { extensions: extensionsEn } },
  interpolation: { escapeValue: false },
})

let allowed = true
vi.mock('../../hooks/useAbilities', () => ({
  useAbilities: () => ({ role: 'admin', can: () => allowed }),
}))
vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ role: 'admin', can: () => allowed }),
}))
vi.mock('@/lib/pollTier', () => ({ pollMs: () => 10 }))

const entry: ProviderCatalogEntry = {
  id: 'scaleway',
  name: 'Scaleway',
  source: 'installable',
  installed: false,
  logo: 'scaleway',
  credentialModes: [],
  credentialFields: [
    {
      name: 'k',
      label: 'Access key',
      secret: false,
      required: true,
      placeholder: '',
    },
    {
      name: 's',
      label: 'Secret key',
      secret: true,
      required: true,
      placeholder: '',
    },
  ],
  sizeBytes: 14_000_000,
  contractOk: true,
  trustTier: 'verified',
  publisher: 'Levelrail',
  license: 'Apache-2.0',
  egressHosts: ['api.scaleway.com'],
  abilities: [],
  summary: '',
  links: { docsHome: '', consoleHome: '' },
  scopes: [],
}

function mockApi(steps: Array<{ status: string; error?: string }>) {
  let i = 0
  const starts: string[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((_url: string, init?: RequestInit) => {
      if (init?.method === 'POST') {
        starts.push(typeof init.body === 'string' ? init.body : '')
        return Promise.resolve(
          new Response(JSON.stringify({ job_id: `j${starts.length}` })),
        )
      }
      const step = steps[Math.min(i, steps.length - 1)]
      i += 1
      return Promise.resolve(new Response(JSON.stringify(step)))
    }),
  )
  return starts
}

function renderSheet(onReady = vi.fn(), onClose = vi.fn()) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={qc}>
      <InstallSheet entry={entry} onReady={onReady} onClose={onClose} />
    </QueryClientProvider>,
  )
  return { onReady, onClose }
}

describe('InstallSheet', () => {
  beforeEach(() => {
    allowed = true
  })
  afterEach(() => {
    cleanup()
    vi.unstubAllGlobals()
  })

  it('shows trust, size, hosts, fields and the billing warning', () => {
    mockApi([{ status: 'ready' }])
    renderSheet()
    expect(screen.getByText('Verified')).toBeTruthy()
    expect(screen.getByText('Apache-2.0')).toBeTruthy()
    expect(screen.getByText('api.scaleway.com')).toBeTruthy()
    expect(screen.getByText(/Secret key/)).toBeTruthy()
    expect(
      screen.getByText('This provider can create billed servers'),
    ).toBeTruthy()
  })

  it('walks the statuses to ready and hands back to the wizard', async () => {
    const starts = mockApi([
      { status: 'downloading' },
      { status: 'verifying' },
      { status: 'starting' },
      { status: 'health' },
      { status: 'ready' },
    ])
    const { onReady } = renderSheet()
    await userEvent.click(screen.getByRole('button', { name: 'Install' }))
    expect(starts).toEqual([JSON.stringify({ id: 'scaleway' })])
    await waitFor(() => expect(onReady).toHaveBeenCalledWith('scaleway'))
    expect(document.querySelectorAll('li[data-state="done"]').length).toBe(5)
  })

  it('shows the error and a Retry that starts a fresh job', async () => {
    const starts = mockApi([
      { status: 'downloading' },
      { status: 'failed', error: 'bad signature' },
    ])
    renderSheet()
    await userEvent.click(screen.getByRole('button', { name: 'Install' }))
    expect(await screen.findByText('bad signature')).toBeTruthy()
    await userEvent.click(screen.getByRole('button', { name: 'Retry' }))
    await waitFor(() => expect(starts).toHaveLength(2))
  })

  it('is read only for a viewer', () => {
    allowed = false
    mockApi([{ status: 'ready' }])
    renderSheet()
    expect(screen.queryByRole('button', { name: 'Install' })).toBeNull()
    expect(
      screen.getByText('Only an admin can install provider plugins.'),
    ).toBeTruthy()
  })
})

import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import extensionsEn from '../../locales/en/extensions.json'
import nodePluginsEn from '../../locales/en/nodePlugins.json'
import type { PluginProviderEntry } from '../../lib/nodeProviders/registry'
import type { ProviderCatalogEntry } from '../../lib/nodeProviders/catalog'
import { AddNodeMethodList } from './AddNodeMethodList'

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['extensions', 'nodePlugins', 'settings', 'nodes', 'common'],
  defaultNS: 'nodes',
  resources: {
    en: { extensions: extensionsEn, nodePlugins: nodePluginsEn },
  },
  interpolation: { escapeValue: false },
})

const navigate = vi.fn()
vi.mock('@tanstack/react-router', () => ({
  Link: ({
    to,
    children,
    ...rest
  }: {
    to: string
    children: React.ReactNode
  }) => (
    <a href={to} {...rest}>
      {children}
    </a>
  ),
  useNavigate: () => navigate,
}))
vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ role: 'admin', can: () => true }),
}))

function cat(over: Partial<ProviderCatalogEntry>): ProviderCatalogEntry {
  return {
    id: 'scaleway',
    name: 'Scaleway',
    source: 'installable',
    installed: false,
    logo: '',
    credentialModes: [],
    credentialFields: [],
    sizeBytes: 0,
    contractOk: true,
    trustTier: 'verified',
    publisher: 'Levelrail',
    license: 'Apache-2.0',
    egressHosts: [],
    abilities: [],
    summary: '',
    links: { docsHome: '', consoleHome: '' },
    scopes: [],
    ...over,
  }
}

function plugin(c: ProviderCatalogEntry): PluginProviderEntry {
  return {
    id: c.id,
    source: 'plugin',
    label: c.name,
    brand: '',
    state: 'available',
    catalog: c,
  }
}

function renderList(plugins: PluginProviderEntry[]) {
  const qc = new QueryClient()
  render(
    <QueryClientProvider client={qc}>
      <AddNodeMethodList
        connected={new Set()}
        loading={false}
        choice={null}
        onChoose={vi.fn()}
        onKubernetes={vi.fn()}
        pluginProviders={plugins}
      />
    </QueryClientProvider>,
  )
}

describe('provider plugin tiles', () => {
  afterEach(cleanup)

  it('opens the install sheet in place instead of navigating', async () => {
    renderList([plugin(cat({}))])
    await userEvent.click(screen.getByRole('button', { name: /more/i }))
    await userEvent.click(screen.getByRole('button', { name: 'Install' }))
    expect(await screen.findByText('Install Scaleway')).toBeTruthy()
    expect(navigate).not.toHaveBeenCalled()
    expect(document.querySelector('a[href="/settings/plugins"]')).toBeNull()
  })

  it('disables a tile whose contract needs a newer Levelrail', async () => {
    renderList([plugin(cat({ id: 'ali', name: 'Ali', contractOk: false }))])
    await userEvent.click(screen.getByRole('button', { name: /more/i }))
    expect(screen.getByRole('button', { name: 'Install' })).toHaveProperty(
      'disabled',
      true,
    )
    expect(screen.getByText('Needs a newer Levelrail')).toBeTruthy()
  })
})

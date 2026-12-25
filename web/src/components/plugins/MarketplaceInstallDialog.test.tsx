import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import en from '../../locales/en/plugins.json'
import enUpdates from '../../locales/en/pluginUpdates.json'
import type {
  MarketplaceEntry,
  MarketplacePreview,
} from '../../queries/pluginMarketplace'
import { InstallJobProgress } from './InstallJobProgress'
import { MarketplaceInstallDialog } from './MarketplaceInstallDialog'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['plugins', 'pluginUpdates'],
  defaultNS: 'plugins',
  resources: { en: { plugins: en, pluginUpdates: enUpdates } },
  interpolation: { escapeValue: false },
})

const digest = 'sha256:' + '1'.repeat(64)

const entry: MarketplaceEntry = {
  id: 'example-notify',
  name: 'Example notify',
  publisher: 'Example Org',
  publisher_key_id: 'ed25519:abc',
  publisher_key_name: 'Example Org',
  version: '1.0.0',
  summary: 'Delivers alerts',
  categories: [],
  icon: '',
  abilities: ['read'],
  outbound_hosts: [],
  digest,
  changelog: '',
  min_version: '',
  source_id: 'default',
  source_name: 'Default',
  verified: true,
  key_trusted: false,
  installed: false,
  installed_version: '',
  update_available: false,
  compatible: true,
}

const preview: MarketplacePreview = {
  entry,
  source_id: 'default',
  source_name: 'Default',
  key_id: 'ed25519:abc',
  key_name: 'Example Org',
  key_trusted: false,
  action: 'install',
  installed_version: '',
  added_abilities: ['read'],
  added_hosts: [],
  effective_hosts: [],
  reapproval_required: false,
}

function renderSheet(fetchMock: ReturnType<typeof vi.fn>) {
  vi.stubGlobal('fetch', fetchMock)
  const qc = new QueryClient({
    defaultOptions: { mutations: { retry: false } },
  })
  render(
    <QueryClientProvider client={qc}>
      <I18nextProvider i18n={i18n}>
        <MarketplaceInstallDialog entry={entry} onClose={vi.fn()} />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

afterEach(() => vi.unstubAllGlobals())

describe('MarketplaceInstallDialog', () => {
  it('needs the publisher key to be trusted before install, then sends only the shown abilities', async () => {
    const fetchMock = vi.fn<
      (url: string, init?: RequestInit) => Promise<Response>
    >((url) => {
      let body: unknown = preview
      if (url.endsWith('/install-jobs')) body = { id: 'j1' }
      else if (url.endsWith('/install-jobs/j1'))
        body = {
          id: 'j1',
          state: 'rolled_back',
          error: 'handshake refused',
          steps: [{ name: 'starting', state: 'failed' }],
        }
      return Promise.resolve(new Response(JSON.stringify(body)))
    })
    renderSheet(fetchMock)
    const install = await screen.findByRole('button', {
      name: 'Install and enable',
    })
    expect((install as HTMLButtonElement).disabled).toBe(true)
    await userEvent.click(screen.getByRole('checkbox'))
    expect((install as HTMLButtonElement).disabled).toBe(false)
    await userEvent.click(install)
    await waitFor(() => {
      expect(screen.getByText('Failed at: Start the plugin')).toBeTruthy()
    })
    const call = fetchMock.mock.calls.find(([u]) => u.endsWith('/install-jobs'))
    const init = call?.[1] as unknown as RequestInit
    expect(JSON.parse(init.body as string)).toEqual({
      source: 'default',
      plugin_id: 'example-notify',
      version: '1.0.0',
      digest,
      abilities: ['read'],
      trust_key_id: 'ed25519:abc',
      outbound_hosts: [],
    })
  })

  it('shows an error with Retry when the listing cannot be verified', async () => {
    renderSheet(
      vi.fn().mockResolvedValue(
        new Response(JSON.stringify({ error: 'bad signature' }), {
          status: 422,
        }),
      ),
    )
    expect(
      await screen.findByText('Could not verify this listing'),
    ).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Retry' })).toBeTruthy()
  })
})

describe('InstallJobProgress', () => {
  it('does not claim an update was undone when it was not', () => {
    render(
      <I18nextProvider i18n={i18n}>
        <InstallJobProgress
          job={{
            id: 'j1',
            plugin_id: 'example-notify',
            version: '2.0.0',
            state: 'failed',
            undo_failed: true,
            error: 'version 2.0.0 is still stored',
            steps: [{ name: 'starting', state: 'failed' }],
          }}
          readError=""
          fromVersion="1.0.0"
        />
      </I18nextProvider>,
    )
    expect(screen.getByText(enUpdates.progress.undoFailed)).toBeTruthy()
    expect(screen.queryByText(enUpdates.progress.unchanged)).toBeNull()
  })
})

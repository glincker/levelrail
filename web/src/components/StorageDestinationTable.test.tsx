import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import settingsEn from '../locales/en/settings.json'
import commonEn from '../locales/en/common.json'
import storagePartsEn from '../locales/en/storageParts.json'
import { createTestQueryClient } from '@/test/testQueryClient'
import { StorageDestinationTable } from './StorageDestinationTable'
import type { StorageDestination } from '../types/storage'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['storageParts', 'settings', 'common'],
  resources: {
    en: {
      storageParts: storagePartsEn,
      settings: settingsEn,
      common: commonEn,
    },
  },
  interpolation: { escapeValue: false },
})

const dest = {
  id: 't1',
  name: 'logs',
  preset: 'aws',
  kind: 's3',
  bucket: 'b',
  quota_bytes: 0,
  used_bytes: 0,
  monthly_cost_usd: 0,
  default_for: [],
  archive_policies: 1,
} as unknown as StorageDestination

describe('StorageDestinationTable delete', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('names the apps archiving to the destination', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(
          new Response(
            JSON.stringify(
              url.endsWith('/policies')
                ? [{ target_id: 't1', app_name: 'web' }]
                : { resources: [] },
            ),
          ),
        ),
      ),
    )
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <I18nextProvider i18n={testI18n}>
          <StorageDestinationTable destinations={[dest]} />
        </I18nextProvider>
      </QueryClientProvider>,
    )
    await userEvent.click(screen.getAllByRole('button', { name: 'Delete' })[0]!)
    expect(
      await screen.findByText(/Log archiving still writes here for: web\./),
    ).toBeInTheDocument()
  })

  it('offers a retry when the archive policy check fails', async () => {
    const fetchMock = vi.fn((url: string) =>
      Promise.resolve(
        url.endsWith('/policies')
          ? new Response(JSON.stringify({ error: 'boom' }), { status: 500 })
          : new Response(JSON.stringify({ resources: [] })),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <I18nextProvider i18n={testI18n}>
          <StorageDestinationTable destinations={[dest]} />
        </I18nextProvider>
      </QueryClientProvider>,
    )
    await userEvent.click(screen.getAllByRole('button', { name: 'Delete' })[0]!)
    const calls = () =>
      fetchMock.mock.calls.filter(([url]) => url.endsWith('/policies')).length
    const retry = await screen.findByRole('button', {
      name: /routeError\.unreachable\.retry|try again|retry/i,
    })
    const before = calls()
    await userEvent.click(retry)
    expect(calls()).toBeGreaterThan(before)
  })
})

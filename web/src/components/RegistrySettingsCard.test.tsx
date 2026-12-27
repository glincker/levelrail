import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import registryEn from '../locales/en/registryCredentials.json'
import settingsEn from '../locales/en/settings.json'
import type { RegistrySettings } from '../queries/registry'
import { RegistrySettingsCard } from './RegistrySettingsCard'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  interpolation: { escapeValue: false },
  ns: ['settings', 'registryCredentials'],
  defaultNS: 'settings',
  resources: {
    en: { settings: settingsEn, registryCredentials: registryEn },
  },
})

afterEach(() => vi.unstubAllGlobals())

describe('RegistrySettingsCard', () => {
  it('asks before disabling the registry', async () => {
    const fetchMock = vi.fn<
      (url: string, init?: RequestInit) => Promise<Response>
    >(() => Promise.resolve(new Response(null, { status: 204 })))
    vi.stubGlobal('fetch', fetchMock)
    const settings = {
      enabled: true,
      host: 'registry.example.com',
      status: 'running',
      has_credentials: true,
      username: 'levelrail',
    } as RegistrySettings
    render(
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={new QueryClient()}>
          <RegistrySettingsCard settings={settings} />
        </QueryClientProvider>
      </I18nextProvider>,
    )

    fireEvent.click(screen.getByRole('button', { name: 'Disable' }))
    expect(fetchMock).not.toHaveBeenCalled()

    fireEvent.click(screen.getByRole('button', { name: 'Disable registry' }))
    await waitFor(() => expect(fetchMock).toHaveBeenCalled())
  })

  it('copies the docker commands for the saved host', async () => {
    const writeText = vi.fn(() => Promise.resolve())
    vi.stubGlobal('navigator', { clipboard: { writeText } })
    render(
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={new QueryClient()}>
          <RegistrySettingsCard
            settings={{
              enabled: true,
              host: 'registry.example.com',
              status: 'running',
              has_credentials: true,
              username: 'levelrail',
            }}
          />
        </QueryClientProvider>
      </I18nextProvider>,
    )

    fireEvent.click(
      screen.getByRole('button', {
        name: 'Copy: docker pull registry.example.com/my-app:latest',
      }),
    )
    await waitFor(() =>
      expect(writeText).toHaveBeenCalledWith(
        'docker pull registry.example.com/my-app:latest',
      ),
    )
  })
})

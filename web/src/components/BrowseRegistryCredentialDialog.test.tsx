import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import registryEn from '../locales/en/registryCredentials.json'
import type { RegistryCredential } from '../types/registryCredential'
import { BrowseRegistryCredentialDialog } from './BrowseRegistryCredentialDialog'

vi.mock('@tanstack/react-router', () => ({
  Link: ({
    search,
    ...props
  }: {
    search: { image: string }
    'aria-label'?: string
  }) => <a {...props} href={`/apps/new?image=${search.image}`} />,
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['registryCredentials'],
  defaultNS: 'registryCredentials',
  resources: { en: { registryCredentials: registryEn } },
})

afterEach(() => vi.unstubAllGlobals())

describe('BrowseRegistryCredentialDialog', () => {
  it('copies a docker pull command for a tag', async () => {
    const writeText = vi.fn(() => Promise.resolve())
    vi.stubGlobal('navigator', { clipboard: { writeText } })
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(
          new Response(
            JSON.stringify(
              url.includes('tags')
                ? { tags: ['v1'] }
                : { repositories: ['web'] },
            ),
            { status: 200 },
          ),
        ),
      ),
    )
    render(
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={new QueryClient()}>
          <BrowseRegistryCredentialDialog
            credential={
              {
                id: 'c1',
                name: 'ghcr',
                registry_host: 'ghcr.io',
              } as RegistryCredential
            }
          />
        </QueryClientProvider>
      </I18nextProvider>,
    )

    fireEvent.click(screen.getByRole('button', { name: 'Browse' }))
    fireEvent.click(await screen.findByRole('button', { name: 'web' }))
    fireEvent.click(
      await screen.findByRole('button', {
        name: 'Copy docker pull command for v1',
      }),
    )
    await waitFor(() =>
      expect(writeText).toHaveBeenCalledWith('docker pull ghcr.io/web:v1'),
    )
  })
})

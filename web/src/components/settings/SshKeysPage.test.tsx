import { render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import commonEn from '../../locales/en/common.json'
import settingsEn from '../../locales/en/settings.json'
import { SshKeysPage } from './SshKeysPage'

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['common', 'settings'],
  defaultNS: 'common',
  resources: { en: { common: commonEn, settings: settingsEn } },
  interpolation: { escapeValue: false },
})

describe('SshKeysPage', () => {
  it('lists stored keys by name and fingerprint without key text', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          Response.json([
            {
              id: 'sshk_1',
              name: 'laptop',
              public_key: 'ssh-ed25519 AAAASECRET',
              key_type: 'ssh-ed25519',
              fingerprint: 'SHA256:abc',
              created_at: '2026-12-15T00:00:00Z',
            },
          ]),
        ),
      ),
    )
    render(
      <QueryClientProvider client={new QueryClient()}>
        <SshKeysPage />
      </QueryClientProvider>,
    )
    expect(await screen.findByText('laptop')).toBeInTheDocument()
    expect(screen.getByText(/SHA256:abc/)).toBeInTheDocument()
    expect(screen.queryByText(/AAAASECRET/)).toBeNull()
  })
})

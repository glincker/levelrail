import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import commonEn from '../../locales/en/common.json'
import sshKeysEn from '../../locales/en/sshKeys.json'
import { SshKeysPage } from './SshKeysPage'

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['common', 'sshKeys'],
  defaultNS: 'common',
  resources: { en: { common: commonEn, sshKeys: sshKeysEn } },
  interpolation: { escapeValue: false },
})

const copyText = vi.hoisted(() => vi.fn(() => Promise.resolve()))
vi.mock('@/lib/clipboard', () => ({ copyText }))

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

  it('filters keys and copies a fingerprint', async () => {
    const key = (id: string, name: string) => ({
      id,
      name,
      key_type: 'ssh-ed25519',
      fingerprint: `SHA256:${id}`,
    })
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          Response.json([key('a', 'laptop'), key('b', 'desktop')]),
        ),
      ),
    )
    render(
      <QueryClientProvider client={new QueryClient()}>
        <SshKeysPage />
      </QueryClientProvider>,
    )
    fireEvent.change(await screen.findByRole('searchbox'), {
      target: { value: 'desk' },
    })
    expect(screen.queryByText('laptop')).toBeNull()
    fireEvent.click(
      screen.getByRole('button', { name: 'Copy fingerprint of desktop' }),
    )
    expect(copyText).toHaveBeenCalledWith('SHA256:b', expect.any(Function))
  })
})

import { render, screen, waitFor } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { DomainConnectButton } from './DomainConnectButton'
import previewEn from '../../locales/en/previewDomain.json'
import { clearStoredUsername, setStoredUsername } from '../../lib/authStore'
import { jsonResponse, stubFetch } from '../../test/proxyTestUtils'
import { createTestQueryClient } from '@/test/testQueryClient'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['previewDomain'],
  defaultNS: 'previewDomain',
  resources: { en: { previewDomain: previewEn } },
  interpolation: { escapeValue: false },
})

const ME = 'ops@example.com'

function mount(status: unknown, root = true, code = 200) {
  stubFetch({
    'GET /api/v1/users': () =>
      jsonResponse([
        {
          id: 'u1',
          email: ME,
          display_name: 'Ops',
          has_password: true,
          providers: [],
          abilities: root ? ['root'] : ['read'],
        },
      ]),
    'GET /api/v1/domains/p.example.com/dns/connect/status?kind=preview': () =>
      new Response(JSON.stringify(status), { status: code }),
  })
  return render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={i18n}>
        <DomainConnectButton domain="p.example.com" kind="preview" />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

describe('DomainConnectButton states', () => {
  beforeEach(() => {
    setStoredUsername(ME)
  })
  afterEach(() => {
    clearStoredUsername()
    vi.unstubAllGlobals()
  })

  it('shows the connect button when the provider supports it', async () => {
    mount({
      enabled: true,
      available: true,
      provider_name: 'Fake DNS',
      dns_ok: false,
    })
    expect(
      await screen.findByRole('button', { name: 'Connect with Fake DNS' }),
    ).toBeTruthy()
    expect(
      screen.getByText(/sends this domain and your server IP/),
    ).toBeTruthy()
  })

  it('stays hidden when the feature is off', async () => {
    const { container } = mount({
      enabled: false,
      available: false,
      dns_ok: false,
    })
    await waitFor(() => {
      expect(screen.queryByRole('status')).toBeNull()
    })
    expect(container.querySelector('button')).toBeNull()
  })

  it('stays hidden when the provider has no support', async () => {
    const { container } = mount({
      enabled: true,
      available: false,
      dns_ok: false,
    })
    await waitFor(() => {
      expect(screen.queryByRole('status')).toBeNull()
    })
    expect(container.querySelector('button')).toBeNull()
  })

  it('stays hidden for a member', async () => {
    const { container } = mount(
      {
        enabled: true,
        available: true,
        provider_name: 'Fake DNS',
        dns_ok: false,
      },
      false,
    )
    await new Promise((r) => setTimeout(r, 50))
    expect(container.querySelector('button')).toBeNull()
  })

  it('shows the provider error', async () => {
    mount({
      enabled: true,
      available: true,
      provider_name: 'Fake DNS',
      dns_ok: false,
      last_result: { error: 'access_denied' },
    })
    expect(await screen.findByText(/access_denied/)).toBeTruthy()
  })

  it('shows a retry when the status fails to load', async () => {
    mount({ error: 'boom' }, true, 500)
    expect(await screen.findByRole('button', { name: /retry/i })).toBeTruthy()
  })
})

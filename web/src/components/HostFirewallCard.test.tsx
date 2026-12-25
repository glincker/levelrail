import { render, screen, waitFor } from '@testing-library/react'
import { commandText } from '@/test/commandText'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { HostFirewallCard } from './HostFirewallCard'
import settingsEn from '../locales/en/settings.json'
import type { HostFirewall } from '../types/hostFirewall'
import { createTestQueryClient } from '@/test/testQueryClient'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['settings'],
  defaultNS: 'settings',
  resources: { en: { settings: settingsEn } },
  interpolation: { escapeValue: false },
})

const off: HostFirewall = {
  installed: true,
  active: false,
  required: [
    { port: 22, protocol: 'tcp' },
    { port: 443, protocol: 'udp' },
  ],
  commands: ['ufw allow 22/tcp', 'ufw allow 443/udp', 'ufw --force enable'],
}

function json(body: unknown): Response {
  return {
    ok: true,
    status: 200,
    json: () => Promise.resolve(body),
  } as Response
}

function renderCard() {
  const client = createTestQueryClient()
  return render(
    <QueryClientProvider client={client}>
      <I18nextProvider i18n={testI18n}>
        <HostFirewallCard />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

afterEach(() => vi.unstubAllGlobals())

describe('HostFirewallCard', () => {
  it('previews the exact commands and only enables after confirming', async () => {
    const calls: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        calls.push(`${init?.method ?? 'GET'} ${url}`)
        return Promise.resolve(json(off))
      }),
    )
    renderCard()
    await userEvent.click(
      await screen.findByRole('button', { name: 'Turn on firewall' }),
    )
    expect(
      await screen.findByText(commandText('ufw allow 22/tcp')),
    ).toBeInTheDocument()
    expect(calls.filter((c) => c.startsWith('POST'))).toEqual([])
    expect(calls.filter((c) => c === 'GET /api/v1/firewall/host')).toHaveLength(
      1,
    )

    await userEvent.click(screen.getByRole('button', { name: 'Confirm' }))
    await waitFor(() =>
      expect(calls).toContain('POST /api/v1/firewall/host/enable'),
    )
  })

  it('lists the kept open ports with no switch when no firewall tool is found', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          json({
            ...off,
            installed: false,
            managed: false,
            backend: 'none',
            published_ports: [
              {
                port: 25,
                protocol: 'tcp',
                app: 'mail',
                bind_address: '0.0.0.0',
                allowed: false,
                filtered: false,
              },
            ],
          }),
        ),
      ),
    )
    renderCard()
    expect(await screen.findByText('No firewall')).toBeInTheDocument()
    expect(screen.getByText('22/tcp')).toBeInTheDocument()
    expect(screen.getByText('443/udp')).toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: 'Turn on firewall' }),
    ).toBeNull()
  })

  it('explains an unmanaged backend and offers no switch', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          json({
            ...off,
            installed: false,
            active: true,
            managed: false,
            backend: 'firewalld',
            detail: 'firewalld is running',
            published_ports: [
              {
                port: 25,
                protocol: 'tcp',
                app: 'mail',
                bind_address: '0.0.0.0',
                allowed: false,
                filtered: true,
              },
            ],
          }),
        ),
      ),
    )
    renderCard()
    expect(await screen.findByText('firewalld (read only)')).toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: 'Turn on firewall' }),
    ).toBeNull()
  })
})

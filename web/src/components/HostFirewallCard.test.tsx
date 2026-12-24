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

describe('HostFirewallCard published ports', () => {
  it('lists a UDP published port with its protocol badge and state', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          json({
            ...off,
            published_ports: [
              {
                port: 53,
                protocol: 'udp',
                app: 'dns',
                service: 'resolver',
                bind_address: '0.0.0.0',
                allowed: false,
              },
            ],
          }),
        ),
      ),
    )
    renderCard()
    expect(await screen.findByText('UDP')).toBeInTheDocument()
    expect(screen.getByText('dns / resolver')).toBeInTheDocument()
    expect(screen.getByText('Not allowed')).toBeInTheDocument()
  })
})

describe('HostFirewallCard loopback binds', () => {
  it('shows a neutral Local only label instead of Not allowed', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          json({
            ...off,
            published_ports: [
              {
                port: 5353,
                protocol: 'udp',
                app: 'dns',
                bind_address: '127.0.0.1',
                allowed: false,
              },
            ],
          }),
        ),
      ),
    )
    renderCard()
    expect(await screen.findByText('Local only')).toBeInTheDocument()
    expect(screen.queryByText('Not allowed')).toBeNull()
  })
})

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

  it('keeps the port lists read only when no firewall tool is found', async () => {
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
    expect(screen.getByText(/No firewall tool was found/)).toBeInTheDocument()
    expect(screen.getByText('22/tcp, 443/udp')).toBeInTheDocument()
    expect(screen.getByText('Not filtered')).toBeInTheDocument()
    expect(screen.queryByText('Allowed')).toBeNull()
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
    expect(screen.getByText(/only manages ufw/)).toBeInTheDocument()
    expect(screen.getByText('Not checked')).toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: 'Turn on firewall' }),
    ).toBeNull()
  })

  it.each([
    [
      'nftables',
      'nft list ruleset',
      'nft add rule inet filter input tcp dport 22 accept',
    ],
    [
      'iptables',
      'iptables -S',
      'iptables -A INPUT -p tcp --dport 22 -j ACCEPT',
    ],
    [
      'firewalld',
      'firewall-cmd --list-all',
      'firewall-cmd --permanent --add-port=22/tcp',
    ],
  ] as const)(
    'shows %s guidance and no ufw commands',
    async (backend, inspect, allow) => {
      vi.stubGlobal(
        'fetch',
        vi.fn(() =>
          Promise.resolve(
            json({
              ...off,
              installed: false,
              active: true,
              managed: false,
              backend,
              detail: `${backend} has an input chain that filters incoming traffic`,
              commands: [inspect, allow],
            }),
          ),
        ),
      )
      renderCard()
      expect(
        await screen.findByText(`${backend} (read only)`),
      ).toBeInTheDocument()
      expect(screen.getByText(/Commands to review/)).toBeInTheDocument()
      expect(screen.getByText(commandText(inspect))).toBeInTheDocument()
      expect(screen.queryByText(commandText(/ufw (allow|--force)/))).toBeNull()
    },
  )

  it('shows no guidance block when ufw manages the firewall', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(json(off))),
    )
    renderCard()
    expect(
      await screen.findByRole('button', { name: 'Turn on firewall' }),
    ).toBeInTheDocument()
    expect(screen.queryByText(/Commands to review/)).toBeNull()
  })
})
